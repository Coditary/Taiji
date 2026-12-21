package web

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

// APKBootstrapBlockID is the custom APK Signing Block entry ID ("taij") used
// to embed Taiji bootstrap configuration without invalidating v2/v3 signatures.
const (
	APKBootstrapBlockID     uint32 = 0x7461696a
	apkVerityPaddingBlockID uint32 = 0x42726577
	apkSigBlockMagic               = "APK Sig Block 42"
	eocdMinSize                    = 22
	eocdMaxComment                 = 65535
)

// APKBootstrap is embedded into personalized Taiji.apk downloads so the app
// connects immediately on first launch without scanning a second QR code.
type APKBootstrap struct {
	ServerURL  string `json:"server_url"`
	Token      string `json:"token"`
	ServerID   string `json:"server_id,omitempty"`
	ServerName string `json:"server_name,omitempty"`
}

type apkSigPair struct {
	id  uint32
	val []byte
}

// InjectAPKBootstrap inserts or replaces the APKBootstrapBlockID entry inside
// an APK's v2/v3 Signing Block while keeping the cryptographic signature valid.
func InjectAPKBootstrap(apkBytes []byte, payload []byte) ([]byte, error) {
	eocdOff, cdOff, blockStart, pairs, err := parseAPKSigningBlock(apkBytes)
	if err != nil {
		return nil, err
	}

	hadVerityPadding := false
	filtered := make([]apkSigPair, 0, len(pairs)+2)
	for _, p := range pairs {
		switch p.id {
		case APKBootstrapBlockID:
			continue
		case apkVerityPaddingBlockID:
			hadVerityPadding = true
			continue
		default:
			filtered = append(filtered, p)
		}
	}
	filtered = append(filtered, apkSigPair{
		id:  APKBootstrapBlockID,
		val: append([]byte(nil), payload...),
	})

	var pairsBuf bytes.Buffer
	for _, p := range filtered {
		_ = binary.Write(&pairsBuf, binary.LittleEndian, uint64(4+len(p.val)))
		_ = binary.Write(&pairsBuf, binary.LittleEndian, p.id)
		pairsBuf.Write(p.val)
	}

	if hadVerityPadding {
		// Keep total APK Signing Block size (8 + pairs + 24) aligned to 4096 bytes.
		curTotal := 8 + pairsBuf.Len() + 24
		rem := curTotal % 4096
		if rem != 0 {
			need := 4096 - rem
			if need < 12 {
				need += 4096
			}
			padPayloadLen := need - 12
			_ = binary.Write(&pairsBuf, binary.LittleEndian, uint64(4+padPayloadLen))
			_ = binary.Write(&pairsBuf, binary.LittleEndian, apkVerityPaddingBlockID)
			pairsBuf.Write(make([]byte, padPayloadLen))
		}
	}

	newSizeOfBlock := uint64(pairsBuf.Len() + 24)
	newTotalBlockSize := 8 + int(newSizeOfBlock)
	newCDOff := int64(blockStart) + int64(newTotalBlockSize)
	if newCDOff < 0 || newCDOff > int64(^uint32(0)) {
		return nil, errors.New("apk exceeds zip32 offset limit")
	}

	var out bytes.Buffer
	out.Grow(len(apkBytes) + len(payload) + 64)
	out.Write(apkBytes[:blockStart])
	_ = binary.Write(&out, binary.LittleEndian, newSizeOfBlock)
	out.Write(pairsBuf.Bytes())
	_ = binary.Write(&out, binary.LittleEndian, newSizeOfBlock)
	out.WriteString(apkSigBlockMagic)
	out.Write(apkBytes[cdOff:eocdOff])

	patchedEOCD := append([]byte(nil), apkBytes[eocdOff:]...)
	binary.LittleEndian.PutUint32(patchedEOCD[16:20], uint32(newCDOff))
	out.Write(patchedEOCD)
	return out.Bytes(), nil
}

// ReadAPKBootstrap extracts the APKBootstrapBlockID payload from an APK.
func ReadAPKBootstrap(apkBytes []byte) ([]byte, error) {
	_, _, _, pairs, err := parseAPKSigningBlock(apkBytes)
	if err != nil {
		return nil, err
	}
	for _, p := range pairs {
		if p.id == APKBootstrapBlockID {
			return append([]byte(nil), p.val...), nil
		}
	}
	return nil, errors.New("bootstrap block not found")
}

func parseAPKSigningBlock(apk []byte) (eocdOff int, cdOff int, blockStart int, pairs []apkSigPair, err error) {
	eocdOff, err = findZIPEOCD(apk)
	if err != nil {
		return 0, 0, 0, nil, err
	}
	cdOff = int(binary.LittleEndian.Uint32(apk[eocdOff+16 : eocdOff+20]))
	if cdOff < 32 || cdOff > eocdOff {
		return 0, 0, 0, nil, fmt.Errorf("invalid central directory offset %d", cdOff)
	}
	if string(apk[cdOff-16:cdOff]) != apkSigBlockMagic {
		return 0, 0, 0, nil, errors.New("missing APK Signing Block v2/v3 magic")
	}
	size2 := binary.LittleEndian.Uint64(apk[cdOff-24 : cdOff-16])
	if size2 < 24 || size2 > uint64(cdOff) {
		return 0, 0, 0, nil, fmt.Errorf("invalid APK Signing Block size %d", size2)
	}
	blockStart = cdOff - int(size2) - 8
	if blockStart < 0 {
		return 0, 0, 0, nil, errors.New("APK Signing Block start out of bounds")
	}
	size1 := binary.LittleEndian.Uint64(apk[blockStart : blockStart+8])
	if size1 != size2 {
		return 0, 0, 0, nil, fmt.Errorf("APK Signing Block size mismatch: %d != %d", size1, size2)
	}

	pos := blockStart + 8
	end := cdOff - 24
	for pos < end {
		if end-pos < 12 {
			return 0, 0, 0, nil, errors.New("truncated APK Signing Block entry")
		}
		pairLen := binary.LittleEndian.Uint64(apk[pos : pos+8])
		pos += 8
		if pairLen < 4 || pairLen > uint64(end-pos) {
			return 0, 0, 0, nil, errors.New("invalid APK Signing Block pair length")
		}
		id := binary.LittleEndian.Uint32(apk[pos : pos+4])
		valLen := int(pairLen - 4)
		val := append([]byte(nil), apk[pos+4:pos+4+valLen]...)
		pos += int(pairLen)
		pairs = append(pairs, apkSigPair{id: id, val: val})
	}
	return eocdOff, cdOff, blockStart, pairs, nil
}

func findZIPEOCD(data []byte) (int, error) {
	if len(data) < eocdMinSize {
		return 0, errors.New("file too small to be a ZIP/APK")
	}
	minPos := len(data) - eocdMinSize - eocdMaxComment
	if minPos < 0 {
		minPos = 0
	}
	for i := len(data) - eocdMinSize; i >= minPos; i-- {
		if data[i] == 0x50 && data[i+1] == 0x4b && data[i+2] == 0x05 && data[i+3] == 0x06 {
			commentLen := int(binary.LittleEndian.Uint16(data[i+20 : i+22]))
			if i+eocdMinSize+commentLen == len(data) {
				return i, nil
			}
		}
	}
	return 0, errors.New("ZIP End of Central Directory not found")
}
