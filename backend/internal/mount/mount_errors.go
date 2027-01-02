package mount

import "errors"

// ErrUnsupportedPlatform is returned when native drive mounting is unavailable on this OS.
var ErrUnsupportedPlatform = errors.New("ERR_MOUNT_UNSUPPORTED_PLATFORM")
