package gateway

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// DBFileName is the spend ledger database file inside the data directory.
const DBFileName = "spend.db"

var (
	ErrBudgetExceeded = errors.New("gateway: budget cap reached")
	ErrLoopBreaker    = errors.New("gateway: loop breaker tripped (repeated identical failures)")
	ErrUnknownTool    = errors.New("gateway: unknown tool")
)

// Entry kinds for the append-only spend ledger.
const (
	KindReservation = "reservation"
	KindActual      = "actual"
	KindRelease     = "release"
	KindAdjustment  = "adjustment"
)

// Reservation states.
const (
	ResHeld     = "held"
	ResSettled  = "settled"
	ResReleased = "released"
)

// SpendSummary is a client's budget position (ledger-derived; the client
// cap itself lives in the clients store).
type SpendSummary struct {
	ClientID       string
	Currency       string
	CapMicros      int64
	ReservedMicros int64
	ActualMicros   int64
	UsedMicros     int64 // actual + held reservations
	UnmeteredCount int64
	Warning80      bool
	CapReached     bool
}

type spendRow struct {
	ID            string `gorm:"primaryKey"`
	ReservationID string `gorm:"not null;uniqueIndex;index"`
	ClientID      string `gorm:"not null;index"`
	StepID        string `gorm:"index"`
	Kind          string `gorm:"not null"`
	Status        string
	AmountMicros  int64
	Currency      string
	Unmetered     bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (spendRow) TableName() string { return "spend_ledger" }

type heartbeatRow struct {
	ClientID  string `gorm:"primaryKey"`
	LastSeen  time.Time
	UpdatedAt time.Time
}

func (heartbeatRow) TableName() string { return "heartbeats" }

type loopRow struct {
	RunID      string `gorm:"primaryKey;uniqueIndex:idx_loop,priority:1"`
	ToolName   string `gorm:"primaryKey;uniqueIndex:idx_loop,priority:2"`
	ArgsDigest string `gorm:"primaryKey;uniqueIndex:idx_loop,priority:3"`
	FailCount  int
	UpdatedAt  time.Time
}

func (loopRow) TableName() string { return "loop_failures" }

// CapLookup resolves a client's spend cap + currency.
type CapLookup func(ctx context.Context, clientID string) (capMicros int64, currency string, err error)

// SpendLedger is the durable append-only spend ledger.
type SpendLedger struct {
	db  *gorm.DB
	cap CapLookup
}

// OpenSpendLedger creates the ledger under dataDir.
func OpenSpendLedger(dataDir string, capLookup CapLookup) (*SpendLedger, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("gateway: data directory is required")
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("gateway: create data directory: %w", err)
	}
	db, err := gorm.Open(sqlite.Open(filepath.Join(dataDir, DBFileName)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, fmt.Errorf("gateway: open spend database: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("gateway: spend handle: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("gateway: ping spend database: %w", err)
	}
	if err := db.Exec("PRAGMA journal_mode(WAL)").Error; err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("gateway: enable WAL: %w", err)
	}
	if err := db.AutoMigrate(&spendRow{}, &heartbeatRow{}, &loopRow{}); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("gateway: migrate spend: %w", err)
	}
	return &SpendLedger{db: db, cap: capLookup}, nil
}

// Close releases the ledger database.
func (l *SpendLedger) Close() error {
	if l == nil || l.db == nil {
		return nil
	}
	sqlDB, err := l.db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

func (l *SpendLedger) capFor(ctx context.Context, clientID string) (int64, string, error) {
	if l.cap == nil {
		return 0, "USD", nil
	}
	return l.cap(ctx, clientID)
}

// Reserve atomically reserves costMicros (nil = unknown cost) for a step.
// Unknown-cost handling follows unknownPolicy: "deny" errors, "require_approval"
// and "allow_unmetered" create a zero-amount unmetered reservation (policy
// outcome is decided at the policy layer; reaching here with approval
// already granted is acknowledged unmetered spend).
func (l *SpendLedger) Reserve(ctx context.Context, clientID, stepID string, costMicros *int64, unknownPolicy string) (string, error) {
	reservationID := "res-" + stepID
	var resultErr error
	err := l.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing spendRow
		err := tx.Where("reservation_id = ?", reservationID).First(&existing).Error
		if err == nil {
			if existing.Status == ResHeld || existing.Status == ResSettled {
				return nil // idempotent re-reserve for same step
			}
			return fmt.Errorf("gateway: reservation %s was released", reservationID)
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		capMicros, currency, capErr := l.capFor(ctx, clientID)
		if capErr != nil {
			return capErr
		}
		now := time.Now()
		row := spendRow{
			ID: "spend-" + reservationID, ReservationID: reservationID,
			ClientID: clientID, StepID: stepID, Kind: KindReservation, Status: ResHeld,
			Currency: currency, CreatedAt: now, UpdatedAt: now,
		}
		if costMicros == nil {
			switch unknownPolicy {
			case "deny":
				resultErr = fmt.Errorf("%w: unknown cost denied by policy", ErrBudgetExceeded)
				return nil
			case "require_approval", "allow_unmetered", "":
				row.Unmetered = true
				row.AmountMicros = 0
			default:
				resultErr = fmt.Errorf("gateway: unknown cost policy %q", unknownPolicy)
				return nil
			}
		} else {
			if *costMicros < 0 {
				return errors.New("gateway: negative cost")
			}
			if capMicros > 0 {
				used, sumErr := sumUsedTx(tx, clientID)
				if sumErr != nil {
					return sumErr
				}
				if used+*costMicros > capMicros {
					resultErr = ErrBudgetExceeded
					return nil
				}
			}
			row.AmountMicros = *costMicros
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("gateway: reserve spend: %w", err)
	}
	if resultErr != nil {
		return "", resultErr
	}
	return reservationID, nil
}

func sumUsedTx(tx *gorm.DB, clientID string) (int64, error) {
	var reserved, actual int64
	if err := tx.Model(&spendRow{}).
		Where("client_id = ? AND kind = ? AND status = ?", clientID, KindReservation, ResHeld).
		Select("COALESCE(SUM(amount_micros), 0)").Scan(&reserved).Error; err != nil {
		return 0, err
	}
	if err := tx.Model(&spendRow{}).
		Where("client_id = ? AND kind = ?", clientID, KindActual).
		Select("COALESCE(SUM(amount_micros), 0)").Scan(&actual).Error; err != nil {
		return 0, err
	}
	return reserved + actual, nil
}

// Check verifies a reservation is still held (execution revalidation).
func (l *SpendLedger) Check(ctx context.Context, _, reservationID string) error {
	var row spendRow
	err := l.db.WithContext(ctx).Where("reservation_id = ?", reservationID).First(&row).Error
	if err != nil {
		return fmt.Errorf("gateway: reservation %s not found", reservationID)
	}
	if row.Status != ResHeld {
		return fmt.Errorf("gateway: reservation %s is %s", reservationID, row.Status)
	}
	return nil
}

// Settle marks a reservation settled and appends the actual entry.
func (l *SpendLedger) Settle(ctx context.Context, reservationID string) error {
	return l.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row spendRow
		if err := tx.Where("reservation_id = ?", reservationID).First(&row).Error; err != nil {
			return err
		}
		if row.Status == ResSettled {
			return nil
		}
		if row.Status != ResHeld {
			return fmt.Errorf("gateway: reservation %s is %s", reservationID, row.Status)
		}
		now := time.Now()
		if err := tx.Model(&spendRow{}).Where("id = ?", row.ID).
			Updates(map[string]any{"status": ResSettled, "updated_at": now}).Error; err != nil {
			return err
		}
		if row.Unmetered {
			return nil
		}
		actual := spendRow{
			ID: "actual-" + reservationID, ReservationID: reservationID + ":actual",
			ClientID: row.ClientID, StepID: row.StepID, Kind: KindActual, Status: ResSettled,
			AmountMicros: row.AmountMicros, Currency: row.Currency,
			CreatedAt: now, UpdatedAt: now,
		}
		return tx.Create(&actual).Error
	})
}

// Release frees a held reservation without an actual charge.
func (l *SpendLedger) Release(ctx context.Context, reservationID string) error {
	now := time.Now()
	res := l.db.WithContext(ctx).Model(&spendRow{}).
		Where("reservation_id = ? AND status = ?", reservationID, ResHeld).
		Updates(map[string]any{"status": ResReleased, "updated_at": now})
	if res.Error != nil {
		return fmt.Errorf("gateway: release spend: %w", res.Error)
	}
	return nil
}

// Summary computes a client's budget position from the ledger.
func (l *SpendLedger) Summary(ctx context.Context, clientID string) (SpendSummary, error) {
	capMicros, currency, err := l.capFor(ctx, clientID)
	if err != nil {
		return SpendSummary{}, err
	}
	var reserved, actual int64
	if err := l.db.WithContext(ctx).Model(&spendRow{}).
		Where("client_id = ? AND kind = ? AND status = ?", clientID, KindReservation, ResHeld).
		Select("COALESCE(SUM(amount_micros), 0)").Scan(&reserved).Error; err != nil {
		return SpendSummary{}, err
	}
	if err := l.db.WithContext(ctx).Model(&spendRow{}).
		Where("client_id = ? AND kind = ?", clientID, KindActual).
		Select("COALESCE(SUM(amount_micros), 0)").Scan(&actual).Error; err != nil {
		return SpendSummary{}, err
	}
	var unmetered int64
	if err := l.db.WithContext(ctx).Model(&spendRow{}).
		Where("client_id = ? AND unmetered = ?", clientID, true).Count(&unmetered).Error; err != nil {
		return SpendSummary{}, err
	}
	used := reserved + actual
	summary := SpendSummary{
		ClientID: clientID, Currency: currency, CapMicros: capMicros,
		ReservedMicros: reserved, ActualMicros: actual, UsedMicros: used,
		UnmeteredCount: unmetered,
	}
	if capMicros > 0 {
		summary.CapReached = used >= capMicros
		summary.Warning80 = used*100 >= capMicros*80
	}
	return summary, nil
}

// --- heartbeats -----------------------------------------------------------

// RecordHeartbeat stamps a client's heartbeat.
func (l *SpendLedger) RecordHeartbeat(ctx context.Context, clientID string) error {
	now := time.Now()
	row := heartbeatRow{ClientID: clientID, LastSeen: now, UpdatedAt: now}
	return l.db.WithContext(ctx).Save(&row).Error
}

// HeartbeatStatus reports last-seen and whether it is overdue.
func (l *SpendLedger) HeartbeatStatus(ctx context.Context, clientID string, window time.Duration) (lastSeen time.Time, overdue bool, err error) {
	var row heartbeatRow
	err = l.db.WithContext(ctx).Where("client_id = ?", clientID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return time.Time{}, true, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	if window <= 0 {
		window = time.Hour
	}
	return row.LastSeen, time.Since(row.LastSeen) > window, nil
}

// --- loop breaker ---------------------------------------------------------

// LoopFailedCount returns recorded identical failures for a run/tool/digest.
func (l *SpendLedger) LoopFailedCount(ctx context.Context, runID, toolName, argsDigest string) (int, error) {
	var row loopRow
	err := l.db.WithContext(ctx).
		Where("run_id = ? AND tool_name = ? AND args_digest = ?", runID, toolName, argsDigest).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return row.FailCount, nil
}

// RecordLoopFailure increments the identical-failure counter and returns it.
func (l *SpendLedger) RecordLoopFailure(ctx context.Context, runID, toolName, argsDigest string) (int, error) {
	var count int
	err := l.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row loopRow
		err := tx.Where("run_id = ? AND tool_name = ? AND args_digest = ?", runID, toolName, argsDigest).First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			row = loopRow{RunID: runID, ToolName: toolName, ArgsDigest: argsDigest, FailCount: 1, UpdatedAt: time.Now()}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			count = 1
			return nil
		}
		if err != nil {
			return err
		}
		row.FailCount++
		row.UpdatedAt = time.Now()
		count = row.FailCount
		return tx.Save(&row).Error
	})
	return count, err
}

// PurgeClient deletes all spend/heartbeat/loop rows for a client.
func (l *SpendLedger) PurgeClient(ctx context.Context, clientID string) error {
	return l.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("client_id = ?", clientID).Delete(&spendRow{}).Error; err != nil {
			return err
		}
		if err := tx.Where("client_id = ?", clientID).Delete(&heartbeatRow{}).Error; err != nil {
			return err
		}
		return nil
	})
}
