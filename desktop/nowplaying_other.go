//go:build !darwin

package desktop

func newNativePlayer(MediaPlayerOptions) nativePlayer { return nil }
