//go:build !windows && !linux && !darwin

package clipboard

import "errors"

func freeSpace(string) (int64, error) { return 0, errors.ErrUnsupported }
