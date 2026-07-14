package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"

	"github.com/klauspost/compress/zstd"
)

// Skippable frame magic numbers: 0x184D2A50 .. 0x184D2A5F
const skippableMagicBase uint32 = 0x184D2A50

// Encode creates a zstd stream: [skippable frames (hidden)] [zstd frame (payload)].
//
// Standard zstd decoders skip skippable frames → they only see the payload.
// Custom decoders can extract both payload and hidden data.
func stegoEncode(payload []byte, hiddenChunks [][]byte) ([]byte, error) {
	var buf bytes.Buffer

	// 1) Write skippable frames first
	for i, chunk := range hiddenChunks {
		frame := buildSkippableFrame(chunk, byte(i%16))
		if _, err := buf.Write(frame); err != nil {
			return nil, fmt.Errorf("write skippable frame: %w", err)
		}
	}

	// 2) Write zstd-compressed payload
	enc, err := zstd.NewWriter(&buf)
	if err != nil {
		return nil, fmt.Errorf("zstd encoder: %w", err)
	}
	if _, err := enc.Write(payload); err != nil {
		return nil, fmt.Errorf("zstd compress: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("zstd close: %w", err)
	}

	return buf.Bytes(), nil
}

// DecodeNormal simulates what every standard zstd decoder does:
// decompresses normal frames and silently skips skippable frames.
func stegoDecodeNormal(data []byte) ([]byte, error) {
	dec, err := zstd.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("zstd decoder: %w", err)
	}
	defer dec.Close()

	result, err := io.ReadAll(dec)
	if err != nil {
		return nil, fmt.Errorf("zstd decompress: %w", err)
	}
	return result, nil
}

// DecodeFull manually parses the stream to extract both the normal payload
// and any data hidden inside skippable frames.
func stegoDecodeFull(data []byte) (payload []byte, hidden [][]byte, err error) {
	r := bytes.NewReader(data)

	for r.Len() > 0 {
		if r.Len() < 4 {
			return nil, nil, fmt.Errorf("truncated stream: %d trailing bytes", r.Len())
		}

		// Read 4-byte magic
		var magic uint32
		if err := binary.Read(r, binary.LittleEndian, &magic); err != nil {
			return nil, nil, fmt.Errorf("read magic: %w", err)
		}

		if isSkippableMagic(magic) {
			// Skippable frame: 4-byte magic + 4-byte size + content
			var frameSize uint32
			if err := binary.Read(r, binary.LittleEndian, &frameSize); err != nil {
				return nil, nil, fmt.Errorf("read frame size: %w", err)
			}

			content := make([]byte, frameSize)
			if _, err := io.ReadFull(r, content); err != nil {
				return nil, nil, fmt.Errorf("read frame content: %w", err)
			}
			hidden = append(hidden, content)
		} else {
			// Normal zstd frame from here to end — prepend the magic we just read
			remaining := make([]byte, 4+r.Len())
			binary.LittleEndian.PutUint32(remaining[0:4], magic)
			r.Read(remaining[4:])

			dec, err := zstd.NewReader(bytes.NewReader(remaining))
			if err != nil {
				return nil, nil, fmt.Errorf("zstd decoder: %w", err)
			}
			result, err := io.ReadAll(dec)
			dec.Close()
			if err != nil {
				return nil, nil, fmt.Errorf("zstd decompress: %w", err)
			}
			payload = result
		}
	}

	if payload == nil {
		return nil, nil, fmt.Errorf("no normal zstd frame found")
	}
	return payload, hidden, nil
}

// ------- helpers -------

func buildSkippableFrame(content []byte, variant byte) []byte {
	frame := make([]byte, 8+len(content))
	binary.LittleEndian.PutUint32(frame[0:4], skippableMagicBase+uint32(variant))
	binary.LittleEndian.PutUint32(frame[4:8], uint32(len(content)))
	copy(frame[8:], content)
	return frame
}

func isSkippableMagic(magic uint32) bool {
	return magic >= skippableMagicBase && magic <= skippableMagicBase+0x0F
}
