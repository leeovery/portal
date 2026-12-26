//go:build !darwin

package project

// asSpelledOnDisk is path itself, on systems whose volumes tell case apart.
func asSpelledOnDisk(path string) string { return path }
