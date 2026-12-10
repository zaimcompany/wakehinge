package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// download is called only with metadata already matched to the expected
// platform filename, official release URL, size and GitHub SHA-256 digest.
func (m *Manager) download(ctx context.Context, asset releaseAsset) (string, error) {
	if m.downloadDir == "" {
		return "", errors.New("İndirilenler klasörü bulunamadı.")
	}
	if err := os.MkdirAll(m.downloadDir, 0700); err != nil {
		return "", errors.New("İndirilenler klasöründe WakeHinge klasörü oluşturulamadı.")
	}
	if info, err := os.Lstat(m.downloadDir); err != nil || !info.IsDir() {
		return "", errors.New("WakeHinge indirme konumu geçerli bir klasör değil.")
	}
	dest := filepath.Join(m.downloadDir, asset.Name)
	info, err := os.Lstat(dest)
	switch {
	case err == nil && !info.Mode().IsRegular():
		return "", errors.New("Güncellemenin indirme yolunda farklı türde bir dosya var.")
	case err == nil && info.Size() == asset.Size:
		file, err := os.Open(dest)
		if err != nil {
			return "", errors.New("Önceden indirilen paket okunamadı.")
		}
		valid := copyAndVerify(io.Discard, file, asset) == nil
		file.Close()
		if valid {
			return dest, nil
		}
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return "", errors.New("İndirme konumuna erişilemedi.")
	}
	resp, err := m.get(ctx, asset.URL, "application/octet-stream")
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			resp.Body.Close()
		}
		return "", errors.New("Güncelleme indirilemedi. Bağlantını kontrol edip tekrar dene.")
	}
	defer resp.Body.Close()
	if resp.ContentLength >= 0 && resp.ContentLength != asset.Size {
		return "", errors.New("İndirilen paketin boyutu sürüm bilgisiyle eşleşmiyor.")
	}
	tmp, err := os.CreateTemp(m.downloadDir, ".wakehinge-download-*")
	if err != nil {
		return "", errors.New("İndirilenler klasörüne yazılamadı.")
	}
	defer os.Remove(tmp.Name())
	err = copyAndVerify(tmp, resp.Body, asset)
	if closeErr := tmp.Close(); err == nil && closeErr != nil {
		err = errors.New("Güncelleme paketi kaydedilemedi.")
	}
	if err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), dest); err != nil {
		return "", errors.New("Doğrulanan paket kaydedilemedi. Dosya açıksa kapatıp tekrar dene.")
	}
	return dest, nil
}

func copyAndVerify(dst io.Writer, src io.Reader, asset releaseAsset) error {
	digest := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, digest), io.LimitReader(src, asset.Size+1))
	if err != nil {
		return errors.New("Paket okunurken veya kaydedilirken hata oluştu. Tekrar dene.")
	}
	if n != asset.Size || !strings.EqualFold(hex.EncodeToString(digest.Sum(nil)), asset.hash()) {
		return errors.New("Güncelleme paketinin SHA-256 doğrulaması başarısız. Yeniden indir.")
	}
	return nil
}
