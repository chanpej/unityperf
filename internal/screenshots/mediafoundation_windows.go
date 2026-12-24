package screenshots

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Minimal Media Foundation bindings. Windows ships the H.264 codecs, so no
// third-party decoder is bundled. Windows N editions need the Media Feature Pack.
var (
	ole32  = windows.NewLazySystemDLL("ole32.dll")
	mfplat = windows.NewLazySystemDLL("mfplat.dll")

	coCreateInstance     = ole32.NewProc("CoCreateInstance")
	mfStartup            = mfplat.NewProc("MFStartup")
	mfShutdown           = mfplat.NewProc("MFShutdown")
	mfCreateMediaType    = mfplat.NewProc("MFCreateMediaType")
	mfCreateSample       = mfplat.NewProc("MFCreateSample")
	mfCreateMemoryBuffer = mfplat.NewProc("MFCreateMemoryBuffer")

	iidTransform     = guid("{bf94c121-5b05-4e6f-8000-ba598961414d}")
	clsidH264Decoder = guid("{62ce7e72-4c71-4d20-b15d-452831a87d9d}")

	mediaVideo     = guid("{73646976-0000-0010-8000-00aa00389b71}")
	formatH264     = guid("{34363248-0000-0010-8000-00aa00389b71}")
	formatNV12     = guid("{3231564e-0000-0010-8000-00aa00389b71}")
	attrMajorType  = guid("{48eba18e-f8c9-4687-bf11-0a74c9f96a8f}")
	attrSubtype    = guid("{f7e34c9a-42e8-4714-b74b-cb29d72c35e5}")
	attrFrameSize  = guid("{1652c33d-d6b2-4012-b834-72030849a37d}")
	attrStride     = guid("{644b4e48-1e02-4516-b0eb-c01ca9d49ac6}")
	attrRange      = guid("{c21b8ee5-b956-4071-8daf-325edf5cab11}")
	attrLowLatency = guid("{9c27891a-ed7a-40e1-88e8-b22727a024ee}")
)

const (
	mfVersion = 0x00020070

	errNeedMoreInput = 0xc00d6d72
	errStreamChange  = 0xc00d6d61

	messageDrain         = 1
	messageBeginStream   = 0x10000000
	messageStartOfStream = 0x10000003

	// Vtable slots.
	comRelease = 2

	attrGetUint32 = 7
	attrGetUint64 = 8
	attrGetGUID   = 10
	attrSetUint32 = 21
	attrSetUint64 = 22
	attrSetGUID   = 24

	sampleGetTime    = 35
	sampleSetTime    = 36
	sampleContiguous = 41
	sampleAddBuffer  = 42

	bufferLock      = 3
	bufferUnlock    = 4
	bufferSetLength = 6

	transformOutputInfo      = 7
	transformAttributes      = 8
	transformOutputAvailable = 14
	transformSetInputType    = 15
	transformSetOutputType   = 16
	transformMessage         = 23
	transformInput           = 24
	transformOutput          = 25
)

func guid(text string) *windows.GUID {
	value, err := windows.GUIDFromString(text)
	if err != nil {
		panic(err)
	}
	return &value
}

type hresult uint32

func (code hresult) Error() string { return fmt.Sprintf("Media Foundation error %#x", uint32(code)) }

func check(code uintptr) error {
	if int32(code) < 0 {
		return hresult(code)
	}
	return nil
}

type comObject struct{ vtable *[64]uintptr }

//go:uintptrescapes
func (object *comObject) call(slot int, args ...uintptr) error {
	var all [6]uintptr
	all[0] = uintptr(unsafe.Pointer(object))
	n := copy(all[1:], args)
	code, _, _ := syscall.SyscallN(object.vtable[slot], all[:n+1]...)
	return check(code)
}

func (object *comObject) release() {
	if object != nil {
		_ = object.call(comRelease)
	}
}

//go:uintptrescapes
func callDLL(proc *windows.LazyProc, args ...uintptr) error {
	if err := proc.Find(); err != nil {
		return err
	}
	code, _, _ := proc.Call(args...)
	return check(code)
}

func (object *comObject) setGUID(key, value *windows.GUID) error {
	return object.call(attrSetGUID, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(value)))
}

func (object *comObject) setUint32(key *windows.GUID, value uint32) error {
	return object.call(attrSetUint32, uintptr(unsafe.Pointer(key)), uintptr(value))
}

func (object *comObject) setPair(key *windows.GUID, high, low int) error {
	return object.call(attrSetUint64, uintptr(unsafe.Pointer(key)), uintptr(uint64(high)<<32|uint64(low)))
}

func (object *comObject) uint32(key *windows.GUID) (value uint32, ok bool) {
	return value, object.call(attrGetUint32, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&value))) == nil
}

func (object *comObject) pair(key *windows.GUID) (high, low int) {
	var value uint64
	if object.call(attrGetUint64, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&value))) != nil {
		return 0, 0
	}
	return int(value >> 32), int(uint32(value))
}

// startMedia prepares the calling goroutine's thread for COM.
func startMedia() (stop func(), err error) {
	runtime.LockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err != nil && err != windows.Errno(1) {
		runtime.UnlockOSThread()
		return nil, err
	}
	if err := callDLL(mfStartup, mfVersion, 0); err != nil {
		windows.CoUninitialize()
		runtime.UnlockOSThread()
		return nil, err
	}
	return func() {
		_ = callDLL(mfShutdown)
		windows.CoUninitialize()
		runtime.UnlockOSThread()
	}, nil
}

func newTransform(class *windows.GUID) (*comObject, error) {
	const inProcess = 1
	var transform *comObject
	err := callDLL(coCreateInstance, uintptr(unsafe.Pointer(class)), 0, inProcess,
		uintptr(unsafe.Pointer(iidTransform)), uintptr(unsafe.Pointer(&transform)))
	return transform, err
}

func newVideoType(format *windows.GUID, width, height int) (*comObject, error) {
	var media *comObject
	if err := callDLL(mfCreateMediaType, uintptr(unsafe.Pointer(&media))); err != nil {
		return nil, err
	}
	for _, err := range []error{media.setGUID(attrMajorType, mediaVideo), media.setGUID(attrSubtype, format), media.setPair(attrFrameSize, width, height)} {
		if err != nil {
			media.release()
			return nil, err
		}
	}
	return media, nil
}

// newSample allocates a sample with room for size bytes and copies data in.
func newSample(size int, data []byte, time100ns int64) (*comObject, error) {
	var sample, buffer *comObject
	if err := callDLL(mfCreateSample, uintptr(unsafe.Pointer(&sample))); err != nil {
		return nil, err
	}
	err := callDLL(mfCreateMemoryBuffer, uintptr(max(size, len(data))), uintptr(unsafe.Pointer(&buffer)))
	if err == nil {
		defer buffer.release()
		err = sample.call(sampleAddBuffer, uintptr(unsafe.Pointer(buffer)))
	}
	if err == nil && len(data) > 0 {
		var memory *byte
		if err = buffer.call(bufferLock, uintptr(unsafe.Pointer(&memory)), 0, 0); err == nil {
			copy(unsafe.Slice(memory, len(data)), data)
			_ = buffer.call(bufferUnlock)
			err = buffer.call(bufferSetLength, uintptr(len(data)))
		}
	}
	if err == nil {
		err = sample.call(sampleSetTime, uintptr(time100ns))
	}
	if err != nil {
		sample.release()
		return nil, err
	}
	return sample, nil
}

// withSampleData lends the sample's bytes to use.
func withSampleData(sample *comObject, use func([]byte) error) error {
	var buffer *comObject
	if err := sample.call(sampleContiguous, uintptr(unsafe.Pointer(&buffer))); err != nil {
		return err
	}
	defer buffer.release()
	var memory *byte
	var length uint32
	if err := buffer.call(bufferLock, uintptr(unsafe.Pointer(&memory)), 0, uintptr(unsafe.Pointer(&length))); err != nil {
		return err
	}
	defer buffer.call(bufferUnlock)
	return use(unsafe.Slice(memory, length))
}

type outputBuffer struct {
	stream uint32
	sample *comObject
	status uint32
	events *comObject
}

// pullSample asks a transform for one output. It reports errNeedMoreInput and
// errStreamChange as errors.
func pullSample(transform *comObject) (*comObject, error) {
	var info struct{ flags, size, alignment uint32 }
	if err := transform.call(transformOutputInfo, 0, uintptr(unsafe.Pointer(&info))); err != nil {
		return nil, err
	}
	const providesSamples = 0x100
	output := new(outputBuffer)
	if info.flags&providesSamples == 0 {
		sample, err := newSample(int(info.size), nil, 0)
		if err != nil {
			return nil, err
		}
		output.sample = sample
	}
	var status uint32
	err := transform.call(transformOutput, 0, 1, uintptr(unsafe.Pointer(output)), uintptr(unsafe.Pointer(&status)))
	output.events.release()
	if err != nil {
		output.sample.release()
		return nil, err
	}
	return output.sample, nil
}
