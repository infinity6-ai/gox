//go:build linux

package filez

import (
	"time"

	"github.com/infinity6-ai/gox/commonz/errorz"
	"golang.org/x/sys/unix"
)

// GetCreatedAt returns the creation time of the file at the given path. It uses
// `unix.Statx` to get the birth time of the file. If the birth time is not
// supported by the file system, it returns `nil`.
func GetCreatedAt(path string) *time.Time {
	var stat unix.Statx_t
	err := unix.Statx(unix.AT_FDCWD, path, unix.AT_STATX_SYNC_AS_STAT, unix.STATX_BTIME, &stat)
	errorz.Check(err)
	if stat.Mask&unix.STATX_BTIME == 0 {
		// not supported
		return nil
	}
	ret := time.Unix(stat.Btime.Sec, int64(stat.Btime.Nsec))
	return &ret
}
