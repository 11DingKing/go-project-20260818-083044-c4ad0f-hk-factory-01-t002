package storage

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
)

const checksumMagic = "CRAK"

// Frame wraps a payload with a magic header, length, and CRC32 checksum.
// Layout: [4 magic][4 length BE][4 CRC BE][payload]
// This is used for both WAL entries and snapshot records.

// EncodeFrame writes a length-prefixed, CRC-checked frame around data.
func EncodeFrame(data []byte) ([]byte, error) {
	if len(data) > 0xFFFFFFFF {
		return nil, fmt.Errorf("frame payload too large: %d", len(data))
	}
	crc := crc32.ChecksumIEEE(data)
	buf := make([]byte, 0, len(data)+12)
	buf = append(buf, []byte(checksumMagic)...)
	buf = binary.BigEndian.AppendUint32(buf, uint32(len(data)))
	buf = binary.BigEndian.AppendUint32(buf, crc)
	buf = append(buf, data...)
	return buf, nil
}

// DecodeFrame reads a frame and validates the checksum.
// Returns the payload and the number of bytes consumed (including header).
func DecodeFrame(data []byte) (payload []byte, consumed int, err error) {
	if len(data) < 12 {
		return nil, 0, fmt.Errorf("frame too short: %d bytes", len(data))
	}
	magic := string(data[:4])
	if magic != checksumMagic {
		return nil, 0, fmt.Errorf("bad frame magic: %q", magic)
	}
	length := binary.BigEndian.Uint32(data[4:8])
	crc := binary.BigEndian.Uint32(data[8:12])
	if uint32(len(data)-12) < length {
		return nil, 0, fmt.Errorf("frame truncated: need %d payload bytes, have %d", length, len(data)-12)
	}
	payload = data[12 : 12+length]
	computed := crc32.ChecksumIEEE(payload)
	if computed != crc {
		return nil, 0, fmt.Errorf("crc mismatch: computed %d, expected %d", computed, crc)
	}
	return payload, 12 + int(length), nil
}

// VerifyFrame checks whether data begins with a valid frame.
func VerifyFrame(data []byte) bool {
	_, _, err := DecodeFrame(data)
	return err == nil
}

// Checksum returns the CRC32 of data.
func Checksum(data []byte) uint32 {
	return crc32.ChecksumIEEE(data)
}
