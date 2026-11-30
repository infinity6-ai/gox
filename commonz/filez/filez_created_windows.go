//go:build windows

package filez

import (
	"os"
	"syscall"
	"time"

	"github.com/infinity6-ai/gox/commonz/errorz"
)

// GetCreatedAt returns the creation time of the file at the given path.
// On Windows, it extracts CreationTime from syscall.Win32FileAttributeData.
func GetCreatedAt(path string) *time.Time {
	fi, err := os.Stat(path)
	errorz.Check(err)

	data, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	if !ok || data == nil {
		return nil
	}

	ret := time.Unix(0, data.CreationTime.Nanoseconds())
	return &ret
}
