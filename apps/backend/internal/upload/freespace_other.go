//go:build !unix

package upload

import "errors"

// freeSpace is not measured off Unix; the write itself fails if the disk
// fills, and the partial file is removed.
func freeSpace(string) (uint64, error) {
	return 0, errors.New("free space is not measured on this platform")
}
