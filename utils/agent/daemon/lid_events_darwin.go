//go:build darwin

package daemon

import (
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
)

const clamshellStateChanged = 0xE0034100

// listenForLidEvents asks macOS to say when the lid moves, so nothing has to
// ask every few seconds. It holds one thread for the life of the process.
func listenForLidEvents(moved func()) bool {
	started := make(chan bool, 1)
	go func() {
		runtime.LockOSThread()
		defer func() {
			if recover() != nil {
				select {
				case started <- false:
				default:
				}
			}
		}()
		iokit, err := purego.Dlopen("/System/Library/Frameworks/IOKit.framework/IOKit", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			started <- false
			return
		}
		foundation, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			started <- false
			return
		}
		var (
			serviceMatching         func(name string) uintptr
			getMatchingService      func(mainPort uint32, matching uintptr) uint32
			notificationPortCreate  func(mainPort uint32) uintptr
			portRunLoopSource       func(port uintptr) uintptr
			addInterestNotification func(port uintptr, service uint32, interest string, callback, context uintptr, notifier *uint32) int32
			runLoopGetCurrent       func() uintptr
			runLoopAddSource        func(loop, source, mode uintptr)
			runLoopRun              func()
		)
		purego.RegisterLibFunc(&serviceMatching, iokit, "IOServiceMatching")
		purego.RegisterLibFunc(&getMatchingService, iokit, "IOServiceGetMatchingService")
		purego.RegisterLibFunc(&notificationPortCreate, iokit, "IONotificationPortCreate")
		purego.RegisterLibFunc(&portRunLoopSource, iokit, "IONotificationPortGetRunLoopSource")
		purego.RegisterLibFunc(&addInterestNotification, iokit, "IOServiceAddInterestNotification")
		purego.RegisterLibFunc(&runLoopGetCurrent, foundation, "CFRunLoopGetCurrent")
		purego.RegisterLibFunc(&runLoopAddSource, foundation, "CFRunLoopAddSource")
		purego.RegisterLibFunc(&runLoopRun, foundation, "CFRunLoopRun")
		modeSymbol, err := purego.Dlsym(foundation, "kCFRunLoopDefaultMode")
		if err != nil {
			started <- false
			return
		}
		defaultMode := **(**uintptr)(unsafe.Pointer(&modeSymbol))

		powerRoot := getMatchingService(0, serviceMatching("IOPMrootDomain"))
		port := notificationPortCreate(0)
		if powerRoot == 0 || port == 0 {
			started <- false
			return
		}
		onMessage := purego.NewCallback(func(_ uintptr, _ uint32, message uint32, _ uintptr) uintptr {
			if message == clamshellStateChanged {
				moved()
			}
			return 0
		})
		var notifier uint32
		if addInterestNotification(port, powerRoot, "IOGeneralInterest", onMessage, 0, &notifier) != 0 {
			started <- false
			return
		}
		runLoopAddSource(runLoopGetCurrent(), portRunLoopSource(port), defaultMode)
		started <- true
		runLoopRun()
	}()
	return <-started
}
