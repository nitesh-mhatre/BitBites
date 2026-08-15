package files

import (
	"database/sql"
	"errors"
	"time"
)

// CopyStatus describes one tracked copy of a file on a drive and whether its
// bytes have been hash-verified against the digest recorded at upload time.
type CopyStatus struct {
	DriveID    int        `json:"driveId"`
	Status     string     `json:"status"`
	VerifiedAt *time.Time `json:"verifiedAt"`
}

// Protection summary statuses. A library is fully protected only when every
// file has at least the required number of verified copies; degraded means
// some files have fewer verified copies than required; action_required means
// at least one file has no verified copy at all.
const (
	ProtectionProtected    = "protected"
	ProtectionAttention    = "attention"
	ProtectionActionNeeded = "action_required"
)

// ProtectionSummary is the per-user redundancy snapshot shown on the Home
// screen: how many verified copies each backed-up file has versus how many
// its storage policy requires (mirror = one per registered drive, independent
// = one).
type ProtectionSummary struct {
	Mode             string      `json:"mode"`
	Policy           string      `json:"policy"`
	CopiesRequired   int         `json:"copiesRequired"`
	TotalFiles       int         `json:"totalFiles"`
	ProtectedFiles   int         `json:"protectedFiles"`
	DegradedFiles    int         `json:"degradedFiles"`
	UnprotectedFiles int         `json:"unprotectedFiles"`
	UnprotectedBytes int64       `json:"unprotectedBytes"`
	CopiesVerified   map[int]int `json:"copiesVerified"`
	Status           string      `json:"status"`
	LastVerification *time.Time  `json:"lastVerification"`
}

// Protection computes the user's redundancy snapshot from the files table and
// the per-drive copy statuses. A file is protected only when its verified
// copy count meets the configured policy; a file with no verified copy always
// reports action_required, never "protected". A verified copy only counts
// while its drive is currently online, so pulling an SD card drops protection
// immediately instead of waiting for the next verification pass.
func (s *Store) Protection(userID int) (ProtectionSummary, error) {
	mode, err := s.DriveMode()
	if err != nil {
		return ProtectionSummary{}, err
	}
	drives, err := s.Drives()
	if err != nil {
		return ProtectionSummary{}, err
	}

	required := 1
	policy := "single_copy"
	if mode == DriveModeMirror {
		policy = "dual_copy"
		required = len(drives)
		if required < 1 {
			required = 1
		}
	}

	online := map[int]bool{}
	for _, drive := range s.onlineDrives() {
		online[drive.ID] = true
	}

	rows, err := s.db.Query(`
		SELECT f.id, f.size, c.drive_id, c.status
		FROM files f
		LEFT JOIN file_copies c ON c.file_id = f.id
		WHERE f.user_id = ?
		ORDER BY f.id, c.drive_id`,
		userID,
	)
	if err != nil {
		return ProtectionSummary{}, err
	}
	defer rows.Close()

	summary := ProtectionSummary{
		Mode:           mode,
		Policy:         policy,
		CopiesRequired: required,
		CopiesVerified: map[int]int{},
	}
	var currentID int
	var currentSize int64
	var verified int
	finish := func() {
		summary.TotalFiles++
		summary.CopiesVerified[verified]++
		switch {
		case verified >= required:
			summary.ProtectedFiles++
		case verified > 0:
			summary.DegradedFiles++
		default:
			summary.UnprotectedFiles++
			summary.UnprotectedBytes += currentSize
		}
	}
	for rows.Next() {
		var id int
		var size int64
		var driveID sql.NullInt64
		var status sql.NullString
		if err := rows.Scan(&id, &size, &driveID, &status); err != nil {
			return ProtectionSummary{}, err
		}
		if currentID != 0 && id != currentID {
			finish()
			verified = 0
		}
		currentID = id
		currentSize = size
		if status.Valid && status.String == CopyVerified && driveID.Valid && online[int(driveID.Int64)] {
			verified++
		}
	}
	if err := rows.Err(); err != nil {
		return ProtectionSummary{}, err
	}
	if currentID != 0 {
		finish()
	}

	switch {
	case summary.TotalFiles == 0 || (summary.UnprotectedFiles == 0 && summary.DegradedFiles == 0):
		summary.Status = ProtectionProtected
	case summary.UnprotectedFiles > 0:
		summary.Status = ProtectionActionNeeded
	default:
		summary.Status = ProtectionAttention
	}

	summary.LastVerification = s.lastVerification()
	return summary, nil
}

// lastVerification returns when the verification worker last finished a file,
// or nil when nothing has been verified yet.
func (s *Store) lastVerification() *time.Time {
	var value string
	err := s.db.QueryRow("SELECT value FROM settings WHERE key = ?", settingLastVerification).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) || err != nil {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return nil
	}
	return &parsed
}

// markVerificationDone records that the verification worker finished a file,
// so the UI can show how fresh protection data is.
func (s *Store) markVerificationDone() error {
	_, err := s.db.Exec(
		"INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		settingLastVerification, formatTime(time.Now().UTC()),
	)
	return err
}

// claimNextVerification atomically claims one file that needs verification:
// either explicitly queued for a manual/periodic integrity run, or a file
// with a still-pending copy (e.g. one that predates copy tracking). Pending
// copies are moved to 'verifying' so concurrent claims cannot double-work a
// file. Returns (0, 0, nil) when nothing is queued.
func (s *Store) claimNextVerification() (userID, fileID int, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()

	err = tx.QueryRow("SELECT file_id FROM verification_queue ORDER BY file_id LIMIT 1").Scan(&fileID)
	if errors.Is(err, sql.ErrNoRows) {
		// Nothing explicitly queued: fall back to files with pending copies.
		err = tx.QueryRow(
			"SELECT DISTINCT file_id FROM file_copies WHERE status = ? ORDER BY file_id LIMIT 1",
			CopyPending,
		).Scan(&fileID)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, tx.Commit()
	}
	if err != nil {
		return 0, 0, err
	}

	if _, err := tx.Exec(
		"UPDATE file_copies SET status = ? WHERE file_id = ? AND status = ?",
		CopyVerifying, fileID, CopyPending,
	); err != nil {
		return 0, 0, err
	}

	if err := tx.QueryRow("SELECT user_id FROM files WHERE id = ?", fileID).Scan(&userID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// The file was deleted while queued; drop its queue entry.
			if _, err := tx.Exec("DELETE FROM verification_queue WHERE file_id = ?", fileID); err != nil {
				return 0, 0, err
			}
			return 0, 0, tx.Commit()
		}
		return 0, 0, err
	}
	return userID, fileID, tx.Commit()
}

// dropVerification removes a file from the verification queue after its
// copies have been checked (or when the file no longer exists).
func (s *Store) dropVerification(fileID int) error {
	_, err := s.db.Exec("DELETE FROM verification_queue WHERE file_id = ?", fileID)
	return err
}
