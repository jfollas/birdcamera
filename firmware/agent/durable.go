package main

import (
	"os"
	"path/filepath"
)

// The camera can lose power at any moment, so photos are flushed to the card, not left in memory.

// writeFileSync writes a new file and returns once it would survive a power cut.
//
// It deliberately does not write a temporary file and rename it. On FAT, a rename creates a
// directory entry with size 0 that is only corrected when the inode is next written, so a power cut
// soon after leaves an empty file. (Seen on the camera, 2026-12-22.) Never overwrite a file that
// matters: write a new one next to it.
func writeFileSync(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
