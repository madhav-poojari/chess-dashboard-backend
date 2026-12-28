package v1

// Where Outdoor Classroom photos are kept:
//   - with the R2 settings present: the same Cloudflare R2 bucket, under outdoor/.
//     OUTDOOR_MEDIA_URL must be the bucket's public address.
//   - without them (a laptop demo): the UPLOAD_DIR folder, served by /outdoor/media/.

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"strings"

	"github.com/madhava-poojari/dashboard-api/internal/config"
	"github.com/madhava-poojari/dashboard-api/internal/utils"
)

const (
	ocMaxUpload   = 10<<20 + 64<<10 // 10 MB photo plus the form around it
	ocMaxSide     = 6000            // pixels; larger images would use too much memory
	ocMediaPrefix = "/api/v1/outdoor/media/"
)

type fileSaver interface {
	SaveFile(subDir, originalFilename string, reader io.Reader) (string, error)
	DeleteFile(key string) error
}

type outdoorMedia struct {
	files     fileSaver
	publicURL string // R2 public address; empty when files are on disk
	dir       string // UPLOAD_DIR
	useR2     bool
}

func newOutdoorMedia(cfg *config.Config) *outdoorMedia {
	m := &outdoorMedia{dir: cfg.UploadDir}
	if cfg.R2AccessKeyID != "" && cfg.R2SecretAccessKey != "" && cfg.R2Endpoint != "" && cfg.R2BucketName != "" {
		m.useR2 = true
		m.publicURL = strings.TrimRight(os.Getenv("OUTDOOR_MEDIA_URL"), "/")
		m.files = utils.NewR2Storage(cfg.R2AccessKeyID, cfg.R2SecretAccessKey, cfg.R2Endpoint, cfg.R2BucketName)
	} else {
		m.files = utils.NewFileStorage(cfg.UploadDir)
	}
	return m
}

func (m *outdoorMedia) save(albumID string, data []byte) (string, error) {
	if m.useR2 && m.publicURL == "" {
		return "", errors.New("OUTDOOR_MEDIA_URL is not set")
	}
	// bytes.Reader (not a Buffer): the R2 upload needs to be able to rewind
	return m.files.SaveFile("outdoor/albums/"+albumID, "photo.jpg", bytes.NewReader(data))
}

// remove deletes an uploaded file. Starter photos ("/assets/…") are not ours to delete.
func (m *outdoorMedia) remove(key string) {
	if !strings.HasPrefix(key, "outdoor/") {
		return
	}
	if err := m.files.DeleteFile(key); err != nil {
		log.Printf("outdoor: could not delete %s: %v", key, err)
	}
}

func (m *outdoorMedia) url(key string) string {
	if strings.HasPrefix(key, "/") {
		return key
	}
	if m.useR2 {
		return m.publicURL + "/" + key
	}
	return ocMediaPrefix + key
}

// ServeHTTP sends photos saved on disk. Only files under outdoor/ can be read,
// so chess uploads in the same folder stay private.
func (m *outdoorMedia) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_, key, _ := strings.Cut(r.URL.Path, "/outdoor/media/")
	if m.useR2 || key != strings.TrimPrefix(path.Clean("/"+key), "/") ||
		!strings.HasPrefix(key, "outdoor/") || !strings.HasSuffix(key, ".jpg") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, path.Join(m.dir, key))
}

// cleanJPEG checks that the upload really is a JPEG and re-writes it, which drops all
// hidden details such as GPS location. The website converts PNG/WebP to JPEG before upload.
func cleanJPEG(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, errors.New("choose a photo up to 10 MB")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format != "jpeg" {
		return nil, errors.New("the photo must be a JPEG image")
	}
	if cfg.Width > ocMaxSide || cfg.Height > ocMaxSide {
		return nil, errors.New("the photo is too large (up to 6000 pixels wide or tall)")
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("the photo is damaged")
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 90}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
