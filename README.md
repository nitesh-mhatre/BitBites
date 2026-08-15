# BitBites

Portable Raspberry Pi backup appliance with a Go backend and Expo/React Native frontend.

## Milestone 1: Authentication

This repo now has:

- `backend/`: Go REST API for bootstrap, register, login, current user, and logout.
- `frontend/`: Expo app screens for first-admin registration, login, session restore, and logout.

The first registered user becomes the admin. After that, new users must be created by an authenticated admin.

## Backend

```bash
cd backend
go run ./cmd/bitbites-server
```

Default API URL: `http://localhost:8080`

For phone access, use the computer or Pi LAN IP instead of `localhost`.

Or from the repo root:

```bash
chmod +x *.sh
./install-backend.sh
./run-backend.sh
```

To list possible phone-reachable backend URLs:

```bash
./show-network.sh
```

## Frontend

This app is pinned to Expo SDK 54.

```bash
cd frontend
npm install
npm start
```

Set `EXPO_PUBLIC_API_URL` if the app needs to reach the Pi or another machine:

```bash
EXPO_PUBLIC_API_URL=http://192.168.1.3:8080 npm start
```

Or from the repo root:

```bash
chmod +x *.sh
./install-frontend.sh
./show-network.sh
EXPO_PUBLIC_API_URL=http://192.168.1.3:8080 ./run-frontend.sh
```

When using WSL, install Go and Node.js/npm inside Ubuntu. Windows-installed tools are not always available inside WSL.
When using Expo Go from WSL, `run-frontend.sh` starts Expo in tunnel mode by default. Override with `EXPO_HOST=lan`, `EXPO_HOST=tunnel`, or `EXPO_HOST=localhost`.
The frontend runner clears Metro cache by default. Override with `EXPO_CLEAR_CACHE=0`.

To check the project-local Expo version, run:

```bash
cd frontend
npm run expo:version
```

For a physical phone, do not use `localhost` for `EXPO_PUBLIC_API_URL`; use the computer or Pi LAN IP.
First test the backend from your phone browser, for example `http://192.168.1.3:8080/api/health`.
If the backend runs inside WSL, the `172.*` WSL IP is usually not reachable from your phone. Use a Windows LAN IP with port forwarding, run the backend directly on Windows, or run the backend on the Pi.

To expose the WSL backend to your phone through Windows, open PowerShell as Administrator and run:

```powershell
Set-Location D:\Repos\BitBites
.\scripts\windows\setup-wsl-port-forward.ps1
```

Run that again after WSL restarts because the WSL IP can change.

## Theme System (Phase 1 UI)

The frontend uses a centralized theme system (see `frontend/src/theme/index.tsx`).
Colors are never hard-coded inside screens or components — everything consumes
semantic tokens such as `theme.colors.background`, `theme.colors.card`, and
`theme.colors.primary`.

### Default theme

The default is **C1 "Vault"**, the dark premium digital-vault theme described in
the BitBites Phase 1 design document:

- Background `#0B0F14`, cards `#151C25`, elevated `#1B2430`
- Text `#F4F7FA`, secondary `#9AA6B2`, muted `#687481`
- Primary accent `#38BDF8` (cyan) with `#6366F1` (indigo) gradient
- Success `#34D399`, warning `#FBBF24`, danger `#FB7185`

### Included themes

`c1` (Vault, default), `light`, `midnight`, `ocean`, `minimal`, and
`highContrast` are defined. Users switch themes in **Settings → Appearance**;
the selection is persisted with AsyncStorage (`bitbites.themeName`).

### Adding a theme

1. Add a `ThemeName` literal and a `Theme` object in
   `frontend/src/theme/index.tsx` using the existing themes as a template.
2. Register it in the `themes` record and `themeList` array.
3. It appears automatically in the Settings picker; no screen changes needed.

### Using the theme in code

```tsx
import { Theme, useThemeStyles } from "./src/theme";

const createStyles = (theme: Theme) =>
  StyleSheet.create({
    card: { backgroundColor: theme.colors.card },
    title: { color: theme.colors.text }
  });

function MyScreen() {
  const { styles, theme } = useThemeStyles(createStyles);
  // styles.card, styles.title, theme.colors.primary, ...
}
```

Screens with many styles define a module-level `createStyles(theme)` factory and
call `useThemeStyles(createStyles)`; inline icon/prop colors use `theme.colors.*`.
The media viewer and on-image overlays stay dark in every theme so photos and
video always pop.

### Phase 2 integration points

- Screens are now theme-ready; the visual redesign (hero cards, storage ring,
  quick actions, albums, map, etc.) can build on the tokens without touching
  color plumbing.
- `theme.gradient`, `theme.radius`, `theme.spacing`, and `theme.typography` are
  available for the new component library.
- Theme state lives in React context (`useTheme`), so a future
  Dark/Light/System setting or accent picker can be added without refactoring
  screens.

## Phase 2 & 3 Status

Most of Phase 2 is implemented in `backend/`: first-admin auth with sessions
(`internal/auth`), SQLite + versioned migrations (v1–v12), versioned REST API
(`/api/...`), multi-drive storage with mirror/independent RAID modes
(`internal/files`), live device status (CPU/memory/disk), SHA-256 upload
verification, albums, playlists, documents/tags/folders, music metadata and
artwork, EXIF GPS, thumbnail caching, backup jobs with WebSocket progress, and
background workers.

### Protection status (Phase 3 redundancy)

The backend now tracks redundancy per file: the `file_copies` table records
which drive holds each copy and whether its bytes have been hash-verified, and
`verification_queue` backs a background integrity worker.

- `GET /api/device/protection` — per-user summary: `status` (`protected` /
  `attention` / `action_required`), `copiesRequired` (mirror = registered
  drives, independent = 1), counts of protected/degraded/unprotected files,
  the verified-copies histogram, and `lastVerification`. A verified copy only
  counts while its drive is online, so pulling an SD card drops protection
  immediately.
- `POST /api/device/verify` (admin) — queues a full re-hash of every copy;
  the worker runs in the background and existing statuses are preserved until
  each file is re-checked, so protection never drops to zero mid-run.
- `GET /api/files/{id}/hash` — now returns per-copy status (`verified` /
  `corrupt` / `missing`) in addition to the canonical `verified` flag.

The Dashboard shows a Protection hero card (status pill, `N/M files
protected`, the `2/2 · 1/2 · 0/2` verified-copies breakdown, last-verification
time, and a Verify-now action for admins).

### Remaining Phase 3 work

Copy re-synchronization after SD reinsertion, periodic (nightly) integrity
scheduling, storage-full estimation before backup, retention/deletion policy
UI, notifications, diagnostics report, and rate limiting.

## Planning

Project tasks, progress notes, bug tracking, and milestone checklists live in `planner/`.
