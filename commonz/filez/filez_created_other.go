//go:build !linux && !darwin && !windows

package filez

import "time"

// GetCreatedAt returns nil on platforms where file birth time is not supported.
func GetCreatedAt(path string) *time.Time {
	return nil
}
