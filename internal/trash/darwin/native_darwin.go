//go:build darwin

package darwin

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const foundationPath = "/System/Library/Frameworks/Foundation.framework/Foundation"

var (
	foundationOnce sync.Once
	foundationErr  error

	clsAutoreleasePool objc.Class
	clsNSString        objc.Class
	clsNSURL           objc.Class
	clsNSFileManager   objc.Class

	selAlloc              objc.SEL
	selInit               objc.SEL
	selDrain              objc.SEL
	selStringWithUTF8     objc.SEL
	selFileURLWithPath    objc.SEL
	selDefaultManager     objc.SEL
	selTrashItemAtURL     objc.SEL
	selPath               objc.SEL
	selUTF8String         objc.SEL
	selLocalizedDesc      objc.SEL
)

func initFoundation() error {
	foundationOnce.Do(func() {
		if _, err := purego.Dlopen(foundationPath, purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
			foundationErr = fmt.Errorf("load Foundation framework: %w", err)
			return
		}
		clsAutoreleasePool = objc.GetClass("NSAutoreleasePool")
		clsNSString = objc.GetClass("NSString")
		clsNSURL = objc.GetClass("NSURL")
		clsNSFileManager = objc.GetClass("NSFileManager")
		if clsAutoreleasePool == 0 || clsNSString == 0 || clsNSURL == 0 || clsNSFileManager == 0 {
			foundationErr = errors.New("required Foundation Objective-C classes unavailable")
			return
		}

		selAlloc = objc.RegisterName("alloc")
		selInit = objc.RegisterName("init")
		selDrain = objc.RegisterName("drain")
		selStringWithUTF8 = objc.RegisterName("stringWithUTF8String:")
		selFileURLWithPath = objc.RegisterName("fileURLWithPath:")
		selDefaultManager = objc.RegisterName("defaultManager")
		selTrashItemAtURL = objc.RegisterName("trashItemAtURL:resultingItemURL:error:")
		selPath = objc.RegisterName("path")
		selUTF8String = objc.RegisterName("UTF8String")
		selLocalizedDesc = objc.RegisterName("localizedDescription")
	})
	return foundationErr
}

// MoveViaNativeTrash moves absPath into the macOS Trash using NSFileManager trashItemAtURL via purego (CGO_ENABLED=0).
func MoveViaNativeTrash(ctx context.Context, absPath string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := initFoundation(); err != nil {
		return "", err
	}

	pool := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(clsAutoreleasePool), selAlloc), selInit)
	defer objc.Send[objc.ID](pool, selDrain)

	nsPath := objc.Send[objc.ID](objc.ID(clsNSString), selStringWithUTF8, absPath)
	if nsPath == 0 {
		return "", fmt.Errorf("create NSString for %q", absPath)
	}
	srcURL := objc.Send[objc.ID](objc.ID(clsNSURL), selFileURLWithPath, nsPath)
	if srcURL == 0 {
		return "", fmt.Errorf("create NSURL for %q", absPath)
	}

	fm := objc.Send[objc.ID](objc.ID(clsNSFileManager), selDefaultManager)
	if fm == 0 {
		return "", errors.New("NSFileManager.defaultManager returned nil")
	}

	var resultingURL objc.ID
	var nsErr objc.ID
	ok := objc.Send[bool](
		fm,
		selTrashItemAtURL,
		srcURL,
		uintptr(unsafe.Pointer(&resultingURL)),
		uintptr(unsafe.Pointer(&nsErr)),
	)
	if !ok {
		if nsErr != 0 {
			descID := objc.Send[objc.ID](nsErr, selLocalizedDesc)
			if descID != 0 {
				if cstr := objc.Send[*byte](descID, selUTF8String); cstr != nil {
					return "", fmt.Errorf("NSFileManager trashItemAtURL failed: %s", cStringToGo(cstr))
				}
			}
		}
		return "", fmt.Errorf("NSFileManager trashItemAtURL failed for %q", absPath)
	}
	if resultingURL == 0 {
		return "", fmt.Errorf("NSFileManager trashItemAtURL returned nil resulting URL for %q", absPath)
	}

	pathID := objc.Send[objc.ID](resultingURL, selPath)
	if pathID == 0 {
		return "", fmt.Errorf("NSFileManager resulting URL has nil path for %q", absPath)
	}
	cstr := objc.Send[*byte](pathID, selUTF8String)
	if cstr == nil {
		return "", fmt.Errorf("NSFileManager resulting path UTF8String is nil for %q", absPath)
	}
	return cStringToGo(cstr), nil
}

func cStringToGo(ptr *byte) string {
	if ptr == nil {
		return ""
	}
	var b []byte
	for i := 0; ; i++ {
		ch := *(*byte)(unsafe.Add(unsafe.Pointer(ptr), i))
		if ch == 0 {
			break
		}
		b = append(b, ch)
	}
	return string(b)
}
