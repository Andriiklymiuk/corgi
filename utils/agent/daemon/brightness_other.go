//go:build !darwin

package daemon

func nativeBrightness() (level float64, known bool, native bool) { return 0, false, false }

func nativeSetBrightness(level float64) (native bool) { return false }

func nativeExternalDisplay() (external bool, native bool) { return false, false }
