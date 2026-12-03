package daemon

import (
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

const brightnessScript = `ObjC.import('CoreGraphics');
$.NSBundle.bundleWithPath('/System/Library/PrivateFrameworks/DisplayServices.framework').load;
ObjC.bindFunction('DisplayServicesGetBrightness', ['int', ['unsigned int', 'float *']]);
ObjC.bindFunction('DisplayServicesSetBrightness', ['int', ['unsigned int', 'float']]);
var display = $.CGMainDisplayID();
%s`

var readBrightness = func() (level float64, known bool) {
	if runtime.GOOS != "darwin" {
		return 0, false
	}
	out, err := runBrightnessScript("var out = Ref(); $.DisplayServicesGetBrightness(display, out) + ' ' + out[0];")
	fields := strings.Fields(out)
	if err != nil || len(fields) != 2 || fields[0] != "0" {
		return 0, false
	}
	level, err = strconv.ParseFloat(fields[1], 64)
	return level, err == nil
}

var setBrightness = func(level float64) {
	if runtime.GOOS != "darwin" {
		return
	}
	_, _ = runBrightnessScript(fmt.Sprintf("$.DisplayServicesSetBrightness(display, %.3f);", level))
}

func runBrightnessScript(body string) (string, error) {
	out, err := exec.Command("osascript", "-l", "JavaScript", "-e", fmt.Sprintf(brightnessScript, body)).Output()
	return strings.TrimSpace(string(out)), err
}

const fullBrightness = 1.0
const darkBelow = 0.01

func brightnessOnOpen(remembered, lastLit, now float64, nowKnown bool) (level float64, change bool) {
	if remembered >= darkBelow {
		return remembered, true
	}
	if !nowKnown || now >= darkBelow {
		return 0, false
	}
	if lastLit >= darkBelow {
		return lastLit, true
	}
	return fullBrightness, true
}
