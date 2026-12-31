# Agenrail brand assets

## Files

- `agenrail-logo.svg` — primary horizontal lockup for **light** backgrounds.
- `agenrail-logo-dark.svg` — horizontal lockup for **dark** backgrounds (README uses this via `<picture>` with `prefers-color-scheme`).
- `agenrail-logo.png` — raster horizontal lockup for light backgrounds (1000×224, transparent).
- `agenrail-mark.svg` — standalone shield/rail mark with transparent background for light contexts.
- `favicon.svg` — compact dark app icon; also used by the embedded web shell.
- `favicon.png` — 192×192 raster fallback for the favicon.
- `social-card.svg` — 1200×630 social preview artwork.
- `social-card.png` — raster social preview generated from the SVG.

## Brand idea

The shield represents the policy boundary. The central rail represents the controlled execution path. The branches represent independently governed client environments. The mint nodes represent tool endpoints and explicit control points.

## Palette

| Token | Hex | Use |
|---|---|---|
| Midnight | `#0B1728` | Primary dark surface |
| Ink | `#142338` | Wordmark and strong text on light surfaces |
| Mint | `#55DFC7` | Control-path accent |
| Mint light | `#75F0D7` | Highlight and active state |
| Slate | `#526174` | Secondary text on light surfaces |
| Cloud | `#F3F7FA` | Wordmark on dark surfaces |
| Frost | `#DCEAF0` | Shield stroke on dark surfaces |
| Mist | `#A8BAC8` | Secondary text on dark surfaces |
| Amber | `#E6AD5B` | Warning accent |
| Red | `#D95D68` | Critical/error accent |

## Usage

Use `agenrail-logo.svg` on light backgrounds and `agenrail-logo-dark.svg` on dark backgrounds. Do not place the light wordmark directly on a dark background (the navy text disappears) or vice versa. `README.md` and `docs/index.md` select the variant with `<picture>` and `prefers-color-scheme`. Use `favicon.svg` or `agenrail-mark.svg` for compact contexts; the mark's dark stroke is intended for light surfaces, so prefer `favicon.svg` on dark surfaces. `web/public/favicon.svg` mirrors `brand/favicon.svg` for the embedded placeholder.

The social card is a launch graphic, not a UI screenshot. Keep clear space around the mark and do not stretch or recolor the shield/rail geometry independently.

The assets are provisional and should be reviewed before a public brand launch, particularly after trademark and domain checks.
