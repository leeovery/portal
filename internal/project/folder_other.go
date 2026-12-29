//go:build !darwin

package project

import "io/fs"

// folderIDOf is none, on systems where Portal can't find a folder by it.
func folderIDOf(fs.FileInfo) folderID { return folderID{} }

// whereNow is nowhere, on systems where Portal can't find a folder that has moved.
func whereNow(folderID, string) (string, error) { return "", fs.ErrNotExist }

// ignoresCase is false, on systems whose volumes tell case apart.
func ignoresCase(string) bool { return false }
