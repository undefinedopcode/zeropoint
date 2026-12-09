//go:build !darwin

package desktop

import "context"

// nativeChoose is the system's own file chooser, where it has no portal:
// none here.
func nativeChoose(context.Context, bool, FileDialog) ([]string, error, bool) { return nil, nil, false }
