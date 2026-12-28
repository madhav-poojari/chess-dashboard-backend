package v1

// Checks for the Outdoor Classroom rules. Run with:  go test ./...

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/madhava-poojari/dashboard-api/internal/models"
)

func goodEvent() models.OCEvent {
	return models.OCEvent{Program: "starry-night", Title: "Starry Night", Start: "2027-01-05", End: "2027-01-06",
		City: "Hyderabad", Venue: "Farm", Age: "8+", Price: 100, SeatsTotal: 10, SeatsLeft: 0,
		Includes: "Food", Payment: "upi"}
}

func TestValidateEvent(t *testing.T) {
	programs := map[string]bool{"starry-night": true}
	ok := goodEvent()
	if err := validateEvent(&ok, programs); err != nil {
		t.Fatalf("good event rejected: %v", err)
	}
	bad := map[string]func(e *models.OCEvent){
		"unknown program":   func(e *models.OCEvent) { e.Program = "nope" },
		"blank title":       func(e *models.OCEvent) { e.Title = "   " },
		"long title":        func(e *models.OCEvent) { e.Title = strings.Repeat("a", 121) },
		"impossible date":   func(e *models.OCEvent) { e.Start = "2027-02-30" },
		"end before start":  func(e *models.OCEvent) { e.End = "2027-01-04" },
		"negative price":    func(e *models.OCEvent) { e.Price = -1 },
		"no seats":          func(e *models.OCEvent) { e.SeatsTotal = 0 },
		"too many left":     func(e *models.OCEvent) { e.SeatsLeft = 11 },
		"bad payment":       func(e *models.OCEvent) { e.Payment = "cash" },
		"script link":       func(e *models.OCEvent) { e.PaymentLink = "javascript:alert(1)" },
		"plain http photo":  func(e *models.OCEvent) { e.Image = "http://example.com/a.jpg" },
		"missing includes":  func(e *models.OCEvent) { e.Includes = "" },
		"null byte in text": func(e *models.OCEvent) { e.Venue = "a\x00b" },
	}
	for name, breakIt := range bad {
		e := goodEvent()
		breakIt(&e)
		if validateEvent(&e, programs) == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestValidateAlbumNeedsPermission(t *testing.T) {
	f := albumForm{Title: "Hampi", Date: "2026-12-05"}
	if validateAlbum(&f) == nil {
		t.Fatal("saved without permission")
	}
	f.Permission = true
	if err := validateAlbum(&f); err != nil {
		t.Fatal(err)
	}
}

func TestLoginLimiter(t *testing.T) {
	l := newLoginLimiter()
	now := time.Now()
	for i := 0; i < ocMaxFailures; i++ {
		if !l.attempt("a@b.c", now) {
			t.Fatalf("try %d blocked", i+1)
		}
	}
	if l.attempt("a@b.c", now) {
		t.Fatal("6th try allowed")
	}
	if !l.attempt("other@b.c", now) {
		t.Fatal("another email blocked")
	}
	if !l.attempt("a@b.c", now.Add(ocLockTime+time.Second)) {
		t.Fatal("still locked after the wait")
	}
}

func TestCleanJPEG(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	var j, p bytes.Buffer
	_ = jpeg.Encode(&j, img, nil)
	_ = png.Encode(&p, img)

	// a comment segment stands in for hidden camera details
	secret := []byte("SECRET-GPS")
	withExtra := append([]byte{0xFF, 0xD8, 0xFF, 0xFE, 0x00, byte(len(secret) + 2)}, secret...)
	withExtra = append(withExtra, j.Bytes()[2:]...)

	out, err := cleanJPEG(bytes.NewReader(withExtra))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, secret) {
		t.Fatal("hidden details were kept")
	}
	for name, data := range map[string][]byte{"png": p.Bytes(), "text": []byte("<script>"), "cut off": j.Bytes()[:40]} {
		if _, err := cleanJPEG(bytes.NewReader(data)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestMediaServesOnlyOutdoorFiles(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"outdoor/albums/a/1.jpg", "gallery/USR1/private.jpg"} {
		full := filepath.Join(dir, f)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		_ = os.WriteFile(full, []byte("x"), 0o644)
	}
	m := &outdoorMedia{dir: dir}
	status := func(path string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/v1/outdoor/media/x", nil)
		r.URL.Path = "/api/v1/outdoor/media/" + path
		m.ServeHTTP(w, r)
		return w.Code
	}
	if code := status("outdoor/albums/a/1.jpg"); code != 200 {
		t.Fatalf("own photo: %d", code)
	}
	for _, path := range []string{"gallery/USR1/private.jpg", "outdoor/../gallery/USR1/private.jpg", "outdoor/albums/a/", ""} {
		if code := status(path); code != 404 {
			t.Errorf("%q gave %d", path, code)
		}
	}
}
