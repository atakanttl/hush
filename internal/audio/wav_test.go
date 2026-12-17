package audio

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFloat32WAVHeaderAndSamples(t *testing.T) {
	samples := []float32{
		0.0, -0.5,
		0.25, 0.75,
		-1.0, 1.0,
		0.125, -0.125,
	}
	raw := make([]byte, len(samples)*4)
	for i, s := range samples {
		binary.LittleEndian.PutUint32(raw[i*4:], math.Float32bits(s))
	}

	var out bytes.Buffer
	const (
		sr       = 44100
		channels = 2
		frames   = 4
	)
	if err := WriteFloat32WAV(&out, bytes.NewReader(raw), sr, channels, frames); err != nil {
		t.Fatalf("WriteFloat32WAV failed: %v", err)
	}

	b := out.Bytes()
	const headerLen = 58
	wantLen := headerLen + len(raw)
	if len(b) != wantLen {
		t.Fatalf("total length = %d, want %d", len(b), wantLen)
	}

	if string(b[0:4]) != "RIFF" {
		t.Fatalf("RIFF magic = %q, want RIFF", string(b[0:4]))
	}
	riffSize := binary.LittleEndian.Uint32(b[4:8])
	if riffSize != uint32(wantLen-8) {
		t.Fatalf("RIFF size = %d, want %d", riffSize, wantLen-8)
	}
	if string(b[8:12]) != "WAVE" {
		t.Fatalf("WAVE magic = %q, want WAVE", string(b[8:12]))
	}

	// fmt chunk
	if string(b[12:16]) != "fmt " {
		t.Fatalf("fmt magic = %q, want 'fmt '", string(b[12:16]))
	}
	fmtSize := binary.LittleEndian.Uint32(b[16:20])
	if fmtSize != 18 {
		t.Fatalf("fmt size = %d, want 18", fmtSize)
	}
	formatTag := binary.LittleEndian.Uint16(b[20:22])
	if formatTag != 3 {
		t.Fatalf("format tag = %d, want 3 (IEEE float)", formatTag)
	}
	gotCh := binary.LittleEndian.Uint16(b[22:24])
	if gotCh != channels {
		t.Fatalf("channels = %d, want %d", gotCh, channels)
	}
	gotSR := binary.LittleEndian.Uint32(b[24:28])
	if gotSR != sr {
		t.Fatalf("sample rate = %d, want %d", gotSR, sr)
	}
	gotByteRate := binary.LittleEndian.Uint32(b[28:32])
	if gotByteRate != uint32(sr*channels*4) {
		t.Fatalf("byte rate = %d, want %d", gotByteRate, sr*channels*4)
	}
	gotAlign := binary.LittleEndian.Uint16(b[32:34])
	if gotAlign != uint16(channels*4) {
		t.Fatalf("block align = %d, want %d", gotAlign, channels*4)
	}
	gotBits := binary.LittleEndian.Uint16(b[34:36])
	if gotBits != 32 {
		t.Fatalf("bits per sample = %d, want 32", gotBits)
	}
	gotCBSize := binary.LittleEndian.Uint16(b[36:38])
	if gotCBSize != 0 {
		t.Fatalf("cbSize = %d, want 0", gotCBSize)
	}

	// fact chunk
	if string(b[38:42]) != "fact" {
		t.Fatalf("fact magic = %q, want fact", string(b[38:42]))
	}
	factSize := binary.LittleEndian.Uint32(b[42:46])
	if factSize != 4 {
		t.Fatalf("fact size = %d, want 4", factSize)
	}
	factSamples := binary.LittleEndian.Uint32(b[46:50])
	if factSamples != frames {
		t.Fatalf("fact sample length = %d, want %d", factSamples, frames)
	}

	// data chunk
	if string(b[50:54]) != "data" {
		t.Fatalf("data magic = %q, want data", string(b[50:54]))
	}
	dataSize := binary.LittleEndian.Uint32(b[54:58])
	if dataSize != uint32(len(raw)) {
		t.Fatalf("data size = %d, want %d", dataSize, len(raw))
	}

	// Sample round-trip
	for i, want := range samples {
		bits := binary.LittleEndian.Uint32(b[headerLen+i*4 : headerLen+(i+1)*4])
		got := math.Float32frombits(bits)
		if got != want {
			t.Fatalf("sample[%d] = %v, want %v", i, got, want)
		}
	}
}

func TestRenderToWAVFile(t *testing.T) {
	const (
		sr       = 44100
		channels = 2
		frames   = 128
	)
	samples := make([]float32, frames*channels)
	raw := make([]byte, len(samples)*4)
	for i := range samples {
		val := float32(math.Sin(float64(i) * 0.1))
		samples[i] = val
		binary.LittleEndian.PutUint32(raw[i*4:], math.Float32bits(val))
	}

	outPath := filepath.Join(t.TempDir(), "test.wav")
	if err := RenderToWAVFile(outPath, bytes.NewReader(raw), sr, channels, frames); err != nil {
		t.Fatalf("RenderToWAVFile failed: %v", err)
	}

	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if len(data) != 58+len(raw) {
		t.Fatalf("file size = %d, want %d", len(data), 58+len(raw))
	}
	if string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		t.Fatalf("invalid RIFF/WAVE header")
	}
	for i, want := range samples {
		bits := binary.LittleEndian.Uint32(data[58+i*4 : 58+(i+1)*4])
		got := math.Float32frombits(bits)
		if got != want {
			t.Fatalf("sample[%d] = %v, want %v", i, got, want)
		}
	}
}

func TestWriteFloat32WAVErrors(t *testing.T) {
	// Short reader must return error.
	var out bytes.Buffer
	err := WriteFloat32WAV(&out, bytes.NewReader([]byte{1, 2, 3}), 44100, 2, 4)
	if err == nil {
		t.Fatal("expected error for truncated input reader, got nil")
	}

	// Invalid parameters.
	if err := WriteFloat32WAV(&out, bytes.NewReader(nil), 0, 2, 0); err == nil {
		t.Fatal("expected error for sampleRate=0")
	}
	if err := WriteFloat32WAV(&out, bytes.NewReader(nil), 44100, 0, 0); err == nil {
		t.Fatal("expected error for channels=0")
	}
	if err := WriteFloat32WAV(&out, bytes.NewReader(nil), 44100, 2, -1); err == nil {
		t.Fatal("expected error for negative frames")
	}

	// RenderToWAVFile cleans up partial file on reader error.
	badPath := filepath.Join(t.TempDir(), "partial.wav")
	if err := RenderToWAVFile(badPath, bytes.NewReader([]byte{1, 2}), 44100, 2, 10); err == nil {
		t.Fatal("expected error for short reader in RenderToWAVFile")
	}
	if _, statErr := os.Stat(badPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected partial file to be removed, stat err = %v", statErr)
	}
}
