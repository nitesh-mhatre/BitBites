# Bug Log

## Open

- None currently logged.

## Resolved

## BUG-001 Frontend Runner Exits In WSL

Status: `Resolved`
Severity: `Medium`
Owner: `Codex`
Found In: `scripts`

### Steps to Reproduce

- [x] Run `run-frontend.sh` from a VS Code WSL terminal.
- [x] Terminal exits with code `1` without enough visible context.

### Expected

The script should show clear setup or runtime errors.

### Actual

VS Code reported only that `wsl.exe -d Ubuntu` terminated with exit code `1`.

### Fix

- [x] Added clearer WSL/npm diagnostics to frontend script.
- [x] Added frontend directory and API URL output.
- [x] Added Expo binary check before starting.
- [x] Added `.gitattributes` to keep shell scripts LF-formatted.

### Comments

- 2026-08-13: Fixed script diagnostics and line-ending guard.

## Bug Template

```md
## BUG-000 Short Title

Status: `Open`
Severity: `Low | Medium | High | Critical`
Owner: `Unassigned`
Found In: `frontend | backend | planner | scripts`

### Steps to Reproduce

- [ ] Step one.

### Expected

Describe expected behavior.

### Actual

Describe actual behavior.

### Comments

- YYYY-MM-DD: Initial report.
```
