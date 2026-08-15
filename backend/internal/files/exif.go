package files

import (
	"io"
	"strings"

	"github.com/rwcarlsen/goexif/exif"
)

// extractGps reads a seekable image file's EXIF block and returns the GPS
// latitude/longitude in decimal degrees, if present. ok=false when the file
// has no EXIF or no GPS tags, which covers non-images and screenshots alike.
func extractGps(r io.ReadSeeker) (lat, lon float64, ok bool) {
	x, err := exif.Decode(r)
	if err != nil {
		return 0, 0, false
	}
	lat, lon, err = x.LatLong()
	if err != nil {
		return 0, 0, false
	}
	if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return 0, 0, false
	}
	return lat, lon, true
}

// storeGps extracts GPS coordinates from a stored image and persists them.
// Non-images are left untouched, and extraction problems are never fatal.
func (s *Store) storeGps(userID, id int) error {
	f, err := s.Get(userID, id)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(f.ContentType, "image/") {
		return nil
	}
	handle, err := s.openBytes(userID, id, f.DriveID)
	if err != nil {
		return nil // bytes missing: nothing to extract
	}
	defer handle.Close()

	lat, lon, ok := extractGps(handle)
	if !ok {
		return nil
	}
	_, err = s.db.Exec(
		"UPDATE files SET lat = ?, lon = ? WHERE id = ? AND user_id = ?",
		lat, lon, id, userID,
	)
	return err
}
