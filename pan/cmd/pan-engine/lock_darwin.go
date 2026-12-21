package main

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// lockDir keeps two engines from writing the same task database.
func lockDir(dir string) (func(), error) {
	file, err := os.OpenFile(filepath.Join(dir, "engine.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		file.Close()
		return nil, err
	}
	return func() { file.Close() }, nil
}
