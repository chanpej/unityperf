package unityprofiler

import (
	"math"
	"math/rand"
)

// ExampleRecording builds a repeatable offline recording, using the same
// encoder as the simulated Player. It never opens a connection.
func ExampleRecording() [][]byte {
	p := NewPlayer()
	raw := [][]byte{EncodeStreamHeader(StreamHeader{FormatVersion: p.StreamVersion, MainThreadID: fakeMainThreadID}, p.Major, p.Minor, p.Patch, p.ReleaseType, p.ReleaseNumber)}
	var meta RecordWriter
	p.writeMetadata(&meta)
	raw = append(raw, EncodeChunk(0, metaThreadID, meta.Bytes()))
	gen := newFrameGenerator(rand.New(rand.NewSource(42)))
	// The decoder publishes each frame at the following main-thread boundary.
	const frames = 240
	for j := 0; j < frames; j++ {
		var main, render RecordWriter
		gen.index++
		shape := gen.shape()
		// Model brief CPU spikes during scene loading.
		x := float64(j)
		ms := 15.1 + 1.2*math.Sin(x*.16) + 0.66*math.Cos(x*.33) + gen.rng.Float64()*1.8
		for _, at := range []float64{39, 84, 124, 150, 183, 214} {
			height := 6.2
			if at == 150 {
				height = 18.5
			}
			ms += height * math.Exp(-math.Pow((x-at)/2.7, 2))
		}
		shape.TotalMs = ms
		shape.ScriptsMs = ms * .44
		shape.RenderMs = ms * .21
		shape.PhysicsMs = ms * .10
		shape.AnimMs = ms * .08
		shape.GCMs = ms * .03
		shape.VSyncMs = ms * .05
		shape.UIMs = ms * .08
		shape.RenderThrM = ms * .35
		shape.MainMs = ms
		shape.GPUMs = ms * .58
		shape.UsedMemMB += math.Floor(x/47) * 7.5
		gen.writeShape(&main, &render, CallstackFlagsDefault, shape)
		raw = append(raw, EncodeChunk(int32(j), fakeMainThreadID, main.Bytes()), EncodeChunk(int32(j), fakeRenderThreadID, render.Bytes()))
	}
	var end RecordWriter
	end.FrameBoundary(gen.index+1, gen.nowNS)
	return append(raw, EncodeChunk(frames, fakeMainThreadID, end.Bytes()))
}
