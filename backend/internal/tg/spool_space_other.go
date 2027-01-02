//go:build !unix

package tg

func tempDirFreeBytes(string) (int64, bool) {
	return 0, false
}
