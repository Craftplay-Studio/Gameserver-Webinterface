// Package safefile writes files in folders that somebody else may control.
package safefile

import (
	"errors"
	"os"
)

// Write replaces a file. A link at its place is replaced as well and never
// followed, so that nobody can lead root or the slave to another file.
func Write(path string, data []byte, mode os.FileMode) error {
	tmp := path + ".neu"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}
