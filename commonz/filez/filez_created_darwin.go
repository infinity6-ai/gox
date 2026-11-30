//go:build darwin

package filez

import (
	"os"
	"syscall"
	"time"

	"github.com/infinity6-ai/gox/commonz/errorz"
)

// GetCreatedAt returns the creation time of the file at the given path.
// On macOS (darwin), it uses the file's Birthtimespec from syscall.Stat_t.
func GetCreatedAt(path string) *time.Time {
	fi, err := os.Stat(path)
	errorz.Check(err)

	stat, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || stat == nil {
		return nil
	}

	ret := time.Unix(stat.Birthtimespec.Sec, stat.Birthtimespec.Nsec)
	return &ret
}
