package archive

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Keep the original relative path and card identity for source validation.
// Only the final destination is flattened.
func (o Options) destination(base, rel string) string {
	if !o.Flat {
		return filepath.Join(base, rel)
	}
	folder := "内置存储"
	if strings.HasPrefix(rel, "SD/") {
		folder = "SD卡"
	}
	return filepath.Join(base, folder, filepath.Base(rel))
}
func (o Options) alternate(name string, sum digest) string {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(filepath.Base(name), ext)
	if o.Flat && len(stem)+len(ext) <= 220 {
		return filepath.Join(filepath.Dir(name), fmt.Sprintf("%s_%x%s", stem, sum[:8], ext))
	}
	return filepath.Join(filepath.Dir(name), fmt.Sprintf("%x%s", sum, ext))
}
