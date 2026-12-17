package audio

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
)

const (
	wavFormatIEEEFloat = 3
	bytesPerFloat32    = 4
)

// WriteFloat32WAV writes a 32-bit IEEE float WAV stream (format tag 3, little-endian)
// reading totalFrames * channels * 4 bytes from r.
func WriteFloat32WAV(w io.Writer, r io.Reader, sampleRate int, channels int, totalFrames int) error {
	if w == nil {
		return errors.New("hush: wav writer must not be nil")
	}
	if r == nil {
		return errors.New("hush: wav reader must not be nil")
	}
	if sampleRate <= 0 {
		return fmt.Errorf("hush: invalid sample rate %d", sampleRate)
	}
	if channels <= 0 {
		return fmt.Errorf("hush: invalid channel count %d", channels)
	}
	if totalFrames < 0 {
		return fmt.Errorf("hush: invalid frame count %d", totalFrames)
	}

	blockAlign := channels * bytesPerFloat32
	dataBytes64 := int64(totalFrames) * int64(blockAlign)
	// RIFF chunk size = 4 ("WAVE") + 26 ("fmt " 18-byte) + 12 ("fact" 4-byte) + 8 ("data" hdr) + dataBytes
	const headerBytesAfterRIFF = 4 + (8 + 18) + (8 + 4) + 8
	if dataBytes64 > math.MaxUint32-headerBytesAfterRIFF {
		return errors.New("hush: wav output exceeds 4 GiB RIFF limit")
	}

	dataBytes := uint32(dataBytes64)
	riffSize := uint32(headerBytesAfterRIFF) + dataBytes
	byteRate := uint32(sampleRate) * uint32(blockAlign)

	var hdr [58]byte
	// RIFF header (12 bytes)
	copy(hdr[0:4], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:8], riffSize)
	copy(hdr[8:12], "WAVE")

	// fmt chunk (26 bytes: 8-byte header + 18-byte WAVEFORMATEX with cbSize=0)
	copy(hdr[12:16], "fmt ")
	binary.LittleEndian.PutUint32(hdr[16:20], 18)
	binary.LittleEndian.PutUint16(hdr[20:22], wavFormatIEEEFloat)
	binary.LittleEndian.PutUint16(hdr[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(hdr[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(hdr[28:32], byteRate)
	binary.LittleEndian.PutUint16(hdr[32:34], uint16(blockAlign))
	binary.LittleEndian.PutUint16(hdr[34:36], 32) // bits per sample
	binary.LittleEndian.PutUint16(hdr[36:38], 0)  // cbSize

	// fact chunk (12 bytes: required by RIFF spec for non-PCM formats)
	copy(hdr[38:42], "fact")
	binary.LittleEndian.PutUint32(hdr[42:46], 4)
	binary.LittleEndian.PutUint32(hdr[46:50], uint32(totalFrames))

	// data chunk header (8 bytes)
	copy(hdr[50:54], "data")
	binary.LittleEndian.PutUint32(hdr[54:58], dataBytes)

	if _, err := w.Write(hdr[:]); err != nil {
		return fmt.Errorf("hush: write wav header: %w", err)
	}

	if dataBytes64 == 0 {
		return nil
	}

	var buf [8192]byte
	remaining := dataBytes64
	for remaining > 0 {
		chunk := len(buf)
		if int64(chunk) > remaining {
			chunk = int(remaining)
		}
		if _, err := io.ReadFull(r, buf[:chunk]); err != nil {
			return fmt.Errorf("hush: read audio samples: %w", err)
		}
		if _, err := w.Write(buf[:chunk]); err != nil {
			return fmt.Errorf("hush: write audio samples: %w", err)
		}
		remaining -= int64(chunk)
	}
	return nil
}

// RenderToWAVFile renders totalFrames from r into a 32-bit float WAV file at path.
func RenderToWAVFile(path string, r io.Reader, sampleRate int, channels int, totalFrames int) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("hush: create wav file: %w", err)
	}

	bw := bufio.NewWriterSize(f, 64*1024)
	if err := WriteFloat32WAV(bw, r, sampleRate, channels, totalFrames); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	if err := bw.Flush(); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return fmt.Errorf("hush: flush wav file: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("hush: close wav file: %w", err)
	}
	return nil
}
