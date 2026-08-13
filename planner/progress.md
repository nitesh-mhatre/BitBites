# Progress Log

## 2026-08-13

Status: `In Progress`

- Created initial BitBites auth milestone scaffold.
- Added Go backend structure with register, login, logout, and current-user endpoints.
- Added Expo frontend structure with register, login, session restore, and logout screens.
- Added project `.gitignore`.
- Added planner folder, task board, milestone checklist, bug log, and local run scripts.
- Added root install scripts for backend Go modules and frontend npm packages.
- Improved local scripts for WSL diagnostics and LF shell-script line endings.
- Pinned frontend dependencies to Expo SDK 54 and made scripts print the project-local Expo version.
- Updated frontend runner to default WSL Expo Go sessions to tunnel mode and warn about phone-to-localhost API URLs.
- Added network helper script and connection hints for phone-to-backend testing across LAN/WSL.
- Improved network helper to warn that WSL private IPs are usually not phone-reachable and to show Windows LAN candidates.
- Simplified network helper output with a recommended phone health URL and exact frontend command.
- Added Windows admin scripts to create and clear a WSL backend port-forward for phone testing.

### Notes

- Local machine currently does not have Go, Node, npm, or gofmt on PATH, so test execution is pending until the toolchains are installed.
