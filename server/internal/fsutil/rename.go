// Package fsutil holds small file helpers shared by packages that must not import each other.
package fsutil

// Rename moves from over to, replacing it. On Windows it retries for a short time when another
// handle (antivirus, the search indexer, a second prdash reading the file) holds the target open
// without delete sharing; elsewhere it is os.Rename.
func Rename(from, to string) error { return rename(from, to) }
