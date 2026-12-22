//go:build windows

package surfaces

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// localeSName is LOCALE_SNAME: the locale's name (`de-DE`, `zh-Hans-CN`, `de-DE_phoneb`).
const localeSName = 0x5c

var procGetLocaleInfoEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetLocaleInfoEx")

// readWindowsLocaleName reads the user's default locale name from Windows (`GetLocaleInfoEx(LOCALE_NAME_USER_DEFAULT, LOCALE_SNAME)`).
// A variable so Windows tests can exercise userLocale without mutating the runner's or developer's Windows account.
var readWindowsLocaleName = func() string {
	name := make([]uint16, localeNameMaxLength)
	// LazyProc.Call is not //go:uintptrescapes and may grow the stack inside Find before SyscallN runs, so pin the buffer.
	var pinner runtime.Pinner
	pinner.Pin(&name[0])
	defer pinner.Unpin()
	// LOCALE_NAME_USER_DEFAULT is a null name.
	length, _, _ := procGetLocaleInfoEx.Call(0, localeSName, uintptr(unsafe.Pointer(&name[0])), localeNameMaxLength) //nolint:gosec // G103: GetLocaleInfoEx writes into the pinned UTF-16 buffer, which the syscall takes as a uintptr.
	if length == 0 {
		// putil.cpp:1808: "If length is 0, then the GetLocaleInfoEx failed": no locale ICU agrees on is en_US (:1861-1863).
		return ""
	}
	return windows.UTF16ToString(name[:min(int(length), len(name))])
}

// userLocale is the user's default locale as ICU's `uprv_getDefaultLocaleID` reads it on Windows (putil.cpp:1796-1869, the
// `U_PLATFORM_USES_ONLY_WIN32_API` branch): `GetLocaleInfoEx(LOCALE_NAME_USER_DEFAULT, LOCALE_SNAME)`, no environment variable.
func userLocale() string {
	return windowsLocaleTag(readWindowsLocaleName())
}
