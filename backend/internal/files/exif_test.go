package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractGps(t *testing.T) {
	handle, err := os.Open(filepath.Join("testdata", "gps-sample.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	defer handle.Close()

	lat, lon, ok := extractGps(handle)
	if !ok {
		t.Fatal("expected GPS coordinates from the sample photo")
	}
	// The fixture is taken at 39.915556N, 116.390833E (Beijing).
	const latEpsilon = 0.001
	if diff := abs(lat - 39.9156); diff > latEpsilon {
		t.Fatalf("unexpected latitude: got %f, want ~39.9156", lat)
	}
	if diff := abs(lon - 116.3908); diff > latEpsilon {
		t.Fatalf("unexpected longitude: got %f, want ~116.3908", lon)
	}
}

func TestStoreGpsPersistsCoordinates(t *testing.T) {
	store := newTestStore(t)

	bytes, err := os.ReadFile(filepath.Join("testdata", "gps-sample.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := store.Create(1, "photo.jpg", "image/jpeg", 0, strings.NewReader(string(bytes)))
	if err != nil {
		t.Fatal(err)
	}
	if f.Lat == nil || f.Lon == nil {
		t.Fatal("expected lat/lon populated after upload")
	}
	if abs(*f.Lat-39.9156) > 0.001 || abs(*f.Lon-116.3908) > 0.001 {
		t.Fatalf("unexpected coordinates: %v, %v", *f.Lat, *f.Lon)
	}

	// Non-images and GPS-less images get no coordinates.
	plain, err := store.Create(1, "note.txt", "text/plain", 0, strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if plain.Lat != nil || plain.Lon != nil {
		t.Fatal("expected no coordinates for a text file")
	}
}

func abs(value float64) float64 {
	if value < 0 {
		return -value
	}
	return value
}
