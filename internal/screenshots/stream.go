package screenshots

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"math/rand/v2"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"unityperf/internal/procutil"
)

const streamInterval = time.Second / 8
const streamSize = 496

var displaySize = regexp.MustCompile(`\bcur=(\d+)x(\d+)\b`)

func streamDimensions(output []byte) (int, int) { return scaledDisplay(output, streamSize, 8) }

// Hardware encoders work on blocks of 16 pixels. 640 is also the JPEG limit.
func videoDimensions(output []byte) (int, int) { return scaledDisplay(output, 640, 16) }

func scaledDisplay(output []byte, limit, block int) (int, int) {
	match := displaySize.FindSubmatch(output)
	if len(match) != 3 {
		return 320, 320
	}
	width, _ := strconv.Atoi(string(match[1]))
	height, _ := strconv.Atoi(string(match[2]))
	if width < 1 || height < 1 || width > 16384 || height > 16384 {
		return 320, 320
	}
	larger := max(width, height)
	scale := func(value int) int {
		return max(block, (value*min(larger, limit)/larger+block/2)/block*block)
	}
	return scale(width), scale(height)
}

// Recorder follows one phone's screen. It prefers the phone's hardware H.264
// encoder and falls back to uncompressed frames, which cost far more GPU time
// and USB bandwidth.
type Recorder struct {
	serial string
	h264   func(context.Context, func(Shot) bool)
	rgb    func(context.Context, func(Shot) bool)

	renewAfter time.Duration
	retryH264  time.Time
	backoff    Backoff
	mode       atomic.Value
}

const (
	ModeH264   = "h264"
	ModeRGB    = "rgb"
	ModeSingle = "single"

	// screenrecord stops by itself after at most 180 seconds. The next
	// recording starts early and takes over once it delivers a picture.
	recordLimit  = 170 * time.Second
	renewalAfter = 155 * time.Second

	startLimit = 5 * time.Second
	// A stream without data either shows a still screen or lost its phone.
	// Restarting tells them apart and refreshes the picture.
	idleLimit = 10 * time.Second
	// Recordings that end sooner than this are treated as failures.
	stableAfter = 5 * time.Second
)

func NewRecorder(serial string) *Recorder {
	r := &Recorder{serial: serial, renewAfter: renewalAfter}
	r.h264, r.rgb = r.recordH264, r.recordRGB
	return r
}

// Mode reports how the most recent shot was captured.
func (r *Recorder) Mode() string {
	mode, _ := r.mode.Load().(string)
	return mode
}

// Backoff spaces out retries of a method that may start working again.
type Backoff struct{ wait time.Duration }

func (b *Backoff) Next() time.Duration {
	b.wait = min(max(time.Minute, b.wait*2), 10*time.Minute)
	return b.wait
}

func (b *Backoff) Reset() { b.wait = 0 }

// Stream records until ctx ends or consume returns false. It returns false if
// the phone cannot stream its screen at the moment.
func (r *Recorder) Stream(ctx context.Context, consume func(Shot) bool) bool {
	var last int64
	stopped := false
	deliver := func(mode string) func(Shot) bool {
		return func(shot Shot) bool {
			if stopped || ctx.Err() != nil {
				return false
			}
			// Lookups by time need ordered shots, also across recordings.
			if shot.TimeNS <= last {
				return true
			}
			last = shot.TimeNS
			r.mode.Store(mode)
			stopped = !consume(shot)
			return !stopped
		}
	}
	for ctx.Err() == nil && !stopped {
		if !time.Now().Before(r.retryH264) {
			if r.follow(ctx, deliver(ModeH264)) {
				r.backoff.Reset()
			}
			if stopped || ctx.Err() != nil {
				break
			}
			r.retryH264 = time.Now().Add(r.backoff.Next())
		}
		started, received := time.Now(), false
		consumeRGB := deliver(ModeRGB)
		r.rgb(ctx, func(shot Shot) bool {
			received = true
			return consumeRGB(shot)
		})
		if !stopped && ctx.Err() == nil && (!received || time.Since(started) < stableAfter) {
			return false
		}
	}
	return true
}

// recording is one screenrecord process.
type recording struct {
	shots   chan Shot
	cancel  context.CancelFunc
	started time.Time
}

// follow chains H.264 recordings without a gap. It returns once they stop
// working and reports whether any of them was stable.
func (r *Recorder) follow(ctx context.Context, consume func(Shot) bool) (worked bool) {
	ctx, cancel := context.WithCancel(ctx)
	var running sync.WaitGroup
	defer running.Wait()
	defer cancel()
	start := func() *recording {
		recordCtx, cancel := context.WithCancel(ctx)
		next := &recording{make(chan Shot), cancel, time.Now()}
		running.Go(func() {
			defer close(next.shots)
			defer cancel()
			r.h264(recordCtx, func(shot Shot) bool {
				select {
				case next.shots <- shot:
					return true
				case <-recordCtx.Done():
					return false
				}
			})
		})
		return next
	}
	current, next := start(), (*recording)(nil)
	renew := time.NewTimer(r.renewAfter)
	defer renew.Stop()
	received, shortRuns := false, 0
	for {
		var upcoming chan Shot
		if next != nil {
			upcoming = next.shots
		}
		select {
		case <-ctx.Done():
			return worked
		case <-renew.C:
			next = start()
		case shot, ok := <-upcoming:
			if !ok {
				next = nil // Keep the current recording until it ends.
				continue
			}
			current.cancel()
			current, next, received = next, nil, true
			renew.Reset(r.renewAfter)
			if !consume(shot) {
				return true
			}
		case shot, ok := <-current.shots:
			if ok {
				received = true
				worked = worked || time.Since(current.started) >= stableAfter
				if !consume(shot) {
					return true
				}
				continue
			}
			if next != nil {
				current, next = next, nil
			} else {
				if time.Since(current.started) >= stableAfter {
					shortRuns = 0
				} else if shortRuns++; !received || shortRuns == 3 {
					return worked
				}
				if !received {
					return worked
				}
				current = start()
			}
			received = false
			renew.Reset(r.renewAfter)
		}
	}
}

// screenrecord starts recording on the phone and returns its output. The
// watchdog stops it when nothing arrives; call reset for every piece of data.
func (r *Recorder) screenrecord(ctx context.Context, format string, size func(display []byte) (int, int)) (output io.Reader, width, height int, reset, stop func(), err error) {
	sizeCtx, cancelSize := context.WithTimeout(ctx, 2*time.Second)
	display, _ := procutil.CommandContext(sizeCtx, "adb", "-s", r.serial, "shell", "dumpsys", "window", "displays").Output()
	cancelSize()
	width, height = size(display)
	ctx, cancel := context.WithTimeout(ctx, recordLimit+startLimit)
	// exec-out merges stderr into the binary stream. Samsung's screenrecord
	// prints a cleanup warning before its first packet, so redirect on-device.
	// A small, moving game picture needs no more than 1.5 Mbps. The exact rate
	// also tells this recording apart from any other on the phone.
	rate := 1_500_000 + rand.IntN(100_000)
	command := fmt.Sprintf("exec screenrecord --output-format=%s --size %dx%d --bit-rate %d --time-limit %d - 2>/dev/null", format, width, height, rate, int(recordLimit.Seconds()))
	cmd := procutil.CommandContext(ctx, "adb", "-s", r.serial, "exec-out", command)
	output, err = cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		cancel()
		return nil, 0, 0, nil, nil, err
	}
	watchdog := time.AfterFunc(startLimit, cancel)
	return output, width, height, func() { watchdog.Reset(idleLimit) }, func() {
		watchdog.Stop()
		cancel()
		_ = cmd.Wait()
		// screenrecord notices the closed connection only at its next picture,
		// so on a still screen it would keep an encoder busy for minutes.
		// The brackets keep pkill from matching its own shell.
		killCtx, cancelKill := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancelKill()
		_ = procutil.CommandContext(killCtx, "adb", "-s", r.serial, "shell", fmt.Sprintf("pkill -f 'bit-rate [%d]%s'", rate/1_000_000, strconv.Itoa(rate)[1:])).Run()
	}, nil
}

func (r *Recorder) recordH264(ctx context.Context, consume func(Shot) bool) {
	output, width, height, reset, stop, err := r.screenrecord(ctx, "h264", videoDimensions)
	if err != nil {
		return
	}
	defer stop()
	_ = decodeStream(output, width, height, reset, consume)
}

type chunk struct {
	data []byte
	at   time.Time
}

// decodeStream turns an H.264 byte stream into shots until it ends.
func decodeStream(input io.Reader, width, height int, reset func(), consume func(Shot) bool) error {
	decoder, err := newH264Decoder(width, height)
	if err != nil {
		return err
	}
	defer decoder.close()
	// Read separately so that decoding never delays the arrival times.
	chunks, done := make(chan chunk, 64), make(chan struct{})
	defer close(done)
	go func() {
		defer close(chunks)
		for {
			data := make([]byte, 64<<10)
			n, err := input.Read(data)
			if n > 0 {
				select {
				case chunks <- chunk{data[:n], time.Now()}:
				case <-done:
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	errStop := errors.New("stopped")
	var limiter rateLimiter
	decode := func(units ...accessUnit) error {
		for _, unit := range units {
			if err := decoder.decode(unit, func(at time.Time, picture func() (*image.YCbCr, error)) error {
				if !limiter.allow(at) {
					return nil
				}
				image, err := picture()
				if err != nil {
					return err
				}
				encoded, err := pictureJPEG(image)
				if err != nil {
					return err
				}
				if !consume(Shot{TimeNS: at.UnixNano(), JPEG: encoded, Streamed: true}) {
					return errStop
				}
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	}
	var splitter unitSplitter
	flush := func() error {
		if unit, ok := splitter.flush(); ok {
			return decode(unit)
		}
		return nil
	}
	const quiet = 500 * time.Millisecond
	idle := time.NewTimer(quiet)
	defer idle.Stop()
	for {
		select {
		case piece, ok := <-chunks:
			if !ok {
				return flush()
			}
			reset()
			idle.Reset(quiet)
			units, err := splitter.push(piece.data, piece.at)
			if err == nil {
				err = decode(units...)
			}
			if err != nil {
				return err
			}
		case <-idle.C:
			if err := flush(); err != nil {
				return err
			}
		}
	}
}

// rateLimiter keeps an average of one picture per streamInterval. Measuring
// from the previous picture instead would round every gap up to a whole
// display refresh and lower the rate.
type rateLimiter struct{ next time.Time }

func (limiter *rateLimiter) allow(at time.Time) bool {
	if at.Before(limiter.next) {
		return false
	}
	if at.Sub(limiter.next) > streamInterval {
		limiter.next = at
	}
	limiter.next = limiter.next.Add(streamInterval)
	return true
}

func (r *Recorder) recordRGB(ctx context.Context, consume func(Shot) bool) {
	output, _, _, reset, stop, err := r.screenrecord(ctx, "frames", func(display []byte) (int, int) {
		width, height := streamDimensions(display)
		if wirelessSerial(r.serial) {
			// Limit uncompressed RGB traffic on the same network as the Profiler.
			width, height = max(8, (width+12)/24*8), max(8, (height+12)/24*8)
		}
		return width, height
	})
	if err != nil {
		return
	}
	defer stop()
	reader := frameStream{pixels: make([]byte, streamSize*streamSize*3)}
	var limiter rateLimiter
	for {
		width, height, err := reader.read(output)
		if err != nil {
			return
		}
		reset()
		now := time.Now()
		if !limiter.allow(now) {
			continue
		}
		encoded, err := thumbnailJPEG(reader.image(width, height))
		if err == nil && !consume(Shot{TimeNS: now.UnixNano(), JPEG: encoded, Streamed: true}) {
			return
		}
	}
}

type frameStream struct {
	pixels []byte
}

func (stream *frameStream) read(input io.Reader) (int, int, error) {
	var header [20]byte
	if _, err := io.ReadFull(input, header[:]); err != nil {
		return 0, 0, err
	}
	packet := binary.LittleEndian.Uint32(header[:4])
	width := binary.LittleEndian.Uint32(header[4:8])
	height := binary.LittleEndian.Uint32(header[8:12])
	stride := binary.LittleEndian.Uint32(header[12:16])
	format := binary.LittleEndian.Uint32(header[16:20])
	if width == 0 || height == 0 || width > streamSize || height > streamSize || stride != width*3 || format != 3 || packet != 16+stride*height {
		return 0, 0, errors.New("unsupported Android screenrecord frame")
	}
	_, err := io.ReadFull(input, stream.pixels[:stride*height])
	return int(width), int(height), err
}

func (stream *frameStream) image(width, height int) *image.RGBA {
	frame := image.NewRGBA(image.Rect(0, 0, width, height))
	for source, destination := 0, 0; destination < len(frame.Pix); source, destination = source+3, destination+4 {
		copy(frame.Pix[destination:destination+3], stream.pixels[source:source+3])
		frame.Pix[destination+3] = 255
	}
	return frame
}
