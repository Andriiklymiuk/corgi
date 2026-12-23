//go:build darwin

package daemon

import (
	"sync"

	"github.com/ebitengine/purego"
)

type screenCalls struct {
	mainDisplay    func() uint32
	isBuiltin      func(display uint32) int32
	onlineDisplays func(max uint32, displays *uint32, count *uint32) int32
	getBrightness  func(display uint32, level *float32) int32
	setBrightness  func(display uint32, level float32) int32
}

var screenLoaded sync.Once
var screen *screenCalls

func nativeScreen() *screenCalls {
	screenLoaded.Do(func() {
		defer func() {
			if recover() != nil {
				screen = nil
			}
		}()
		graphics, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		services, err := purego.Dlopen("/System/Library/PrivateFrameworks/DisplayServices.framework/DisplayServices", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		calls := &screenCalls{}
		purego.RegisterLibFunc(&calls.mainDisplay, graphics, "CGMainDisplayID")
		purego.RegisterLibFunc(&calls.isBuiltin, graphics, "CGDisplayIsBuiltin")
		purego.RegisterLibFunc(&calls.onlineDisplays, graphics, "CGGetOnlineDisplayList")
		purego.RegisterLibFunc(&calls.getBrightness, services, "DisplayServicesGetBrightness")
		purego.RegisterLibFunc(&calls.setBrightness, services, "DisplayServicesSetBrightness")
		screen = calls
	})
	return screen
}

func nativeBrightness() (level float64, known bool, native bool) {
	calls := nativeScreen()
	if calls == nil {
		return 0, false, false
	}
	var read float32
	if calls.getBrightness(calls.mainDisplay(), &read) != 0 {
		return 0, false, true
	}
	return float64(read), true, true
}

func nativeSetBrightness(level float64) (native bool) {
	calls := nativeScreen()
	if calls == nil {
		return false
	}
	calls.setBrightness(calls.mainDisplay(), float32(level))
	return true
}

func nativeExternalDisplay() (external bool, native bool) {
	calls := nativeScreen()
	if calls == nil {
		return false, false
	}
	var displays [16]uint32
	var count uint32
	if calls.onlineDisplays(uint32(len(displays)), &displays[0], &count) != 0 {
		return false, false
	}
	for _, display := range displays[:count] {
		if calls.isBuiltin(display) == 0 {
			return true, true
		}
	}
	return false, true
}
