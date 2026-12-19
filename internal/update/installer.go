package update

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mehdizabo/QuotaVault/internal/security"
)

var ErrHashMismatch = errors.New("update file SHA-256 mismatch")

func ParseSHA256Digest(raw string) (string, bool) {
	const prefix = "sha256:"
	if len(raw) != len(prefix)+64 || !strings.EqualFold(raw[:len(prefix)], prefix) {
		return "", false
	}
	digest := raw[len(prefix):]
	decoded, err := hex.DecodeString(digest)
	if err != nil || len(decoded) != 32 {
		return "", false
	}
	return strings.ToLower(digest), true
}

type Stage int

const (
	StageDownloading Stage = iota
	StageVerifying
)

type Progress struct {
	Stage   Stage
	Percent int
}

func securityURLAllowed(raw string) bool {
	return security.IsAllowedUpdateURL(raw)
}

func verifyDownloadedHash(path, expected string) error {
	return verifyFileSHA256(path, expected)
}

func verifyFileSHA256(path, expected string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open update for verification: %w", err)
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return fmt.Errorf("hash update file: %w", err)
	}
	expectedBytes, err := hex.DecodeString(expected)
	if err != nil || len(expectedBytes) != sha256.Size {
		return errors.New("expected SHA-256 digest is invalid")
	}
	if subtle.ConstantTimeCompare(hash.Sum(nil), expectedBytes) != 1 {
		return ErrHashMismatch
	}
	return nil
}

type downloadProgressWriter struct {
	writer      io.Writer
	size        int64
	written     int64
	report      func(Progress)
	lastPercent int
}

func (w *downloadProgressWriter) Write(data []byte) (int, error) {
	count, err := w.writer.Write(data)
	w.written += int64(count)
	percent := int(w.written * 100 / w.size)
	if percent > 100 {
		percent = 100
	}
	if percent != w.lastPercent {
		w.lastPercent = percent
		reportProgress(w.report, Progress{Stage: StageDownloading, Percent: percent})
	}
	return count, err
}

func reportProgress(report func(Progress), progress Progress) {
	if report != nil {
		report(progress)
	}
}
