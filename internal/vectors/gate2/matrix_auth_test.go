package gate2_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

func TestA11PocketBaseAuthFlowsWithNcruces(t *testing.T) {
	pb := newExperimentApp(t)

	users, err := pb.FindCollectionByNameOrId("users")
	if err != nil || users == nil {
		t.Fatalf("users auth collection missing (err=%v, users=%v)", err, users)
	}
	user := core.NewRecord(users)
	user.SetEmail("matrix@example.test")
	user.SetPassword("correct-horse")
	user.SetVerified(true)
	if err := pb.Save(user); err != nil {
		t.Fatalf("save user record: %v", err)
	}

	superusers, err := pb.FindCollectionByNameOrId(core.CollectionNameSuperusers)
	if err != nil || superusers == nil {
		t.Fatalf("superusers collection missing (err=%v, collection=%v)", err, superusers)
	}
	superUser := core.NewRecord(superusers)
	superUser.SetEmail("superuser@example.test")
	superUser.SetPassword("correct-horse")
	superUser.SetVerified(true)
	if err := pb.Save(superUser); err != nil {
		t.Fatalf("save superuser record: %v", err)
	}

	apiRouter, err := apis.NewRouter(pb)
	if err != nil {
		t.Fatalf("apis.NewRouter() error = %v", err)
	}
	handler, err := apiRouter.BuildMux()
	if err != nil {
		t.Fatalf("apiRouter.BuildMux() error = %v", err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	postAuth := func(collection, identity, password string) (int, map[string]any) {
		body, _ := json.Marshal(map[string]string{"identity": identity, "password": password})
		req, err := http.NewRequest(http.MethodPost, server.URL+"/api/collections/"+collection+"/auth-with-password",
			bytes.NewReader(body))
		if err != nil {
			t.Fatalf("build auth request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("auth request error: %v", err)
		}
		defer resp.Body.Close()
		var payload map[string]any
		if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusUnauthorized {
			if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
				t.Fatalf("decode auth response: %v", err)
			}
		}
		return resp.StatusCode, payload
	}

	status, payload := postAuth("users", "matrix@example.test", "correct-horse")
	if status != http.StatusOK {
		t.Fatalf("user auth status = %d, want 200 (payload=%v)", status, payload)
	}
	token, _ := payload["token"].(string)
	if token == "" {
		t.Fatalf("user auth response has no token: %v", payload)
	}

	status, payload = postAuth("users", "matrix@example.test", "wrong-password")
	if status != http.StatusBadRequest {
		t.Fatalf("wrong user password status = %d, want 400 (payload=%v)", status, payload)
	}

	status, payload = postAuth("_superusers", "superuser@example.test", "correct-horse")
	if status != http.StatusOK {
		t.Fatalf("superuser auth status = %d, want 200 (payload=%v)", status, payload)
	}

	refreshReq, err := http.NewRequest(http.MethodPost, server.URL+"/api/collections/users/auth-refresh", nil)
	if err != nil {
		t.Fatalf("build refresh request: %v", err)
	}
	refreshReq.Header.Set("Authorization", token)
	refreshResp, err := http.DefaultClient.Do(refreshReq)
	if err != nil {
		t.Fatalf("refresh request error: %v", err)
	}
	defer refreshResp.Body.Close()
	if refreshResp.StatusCode != http.StatusOK {
		t.Fatalf("auth refresh status = %d, want 200", refreshResp.StatusCode)
	}
	var refreshPayload struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(refreshResp.Body).Decode(&refreshPayload); err != nil {
		t.Fatalf("decode refresh response: %v", err)
	}
	if refreshPayload.Token == "" {
		t.Fatalf("refresh response has no token")
	}
}
