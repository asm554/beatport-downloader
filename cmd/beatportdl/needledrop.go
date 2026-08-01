package main

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/grafov/m3u8"
	"github.com/vbauerster/mpb/v8"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type StreamKey struct {
	Value []byte
	IV    []byte
}

func (app *application) getStreamSegments(stream string) (*[]string, *StreamKey, error) {
	req, err := http.NewRequestWithContext(app.ctx, http.MethodGet, stream, nil)
	if err != nil {
		return nil, nil, err
	}
	resp, err := downloadHTTPClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("request failed with status code: %d", resp.StatusCode)
	}
	playlist, _, err := m3u8.DecodeFrom(resp.Body, true)
	if err != nil {
		return nil, nil, err
	}
	playlistURL, err := url.Parse(stream)
	if err != nil {
		return nil, nil, err
	}
	media, ok := playlist.(*m3u8.MediaPlaylist)
	if !ok {
		return nil, nil, errors.New("expected a media playlist, got a master playlist")
	}
	var segments []string
	var streamKey StreamKey
	for i, segment := range media.Segments {
		if segment == nil {
			break
		}
		if i == 0 {
			if segment.Key == nil || segment.Key.URI == "" {
				return nil, nil, errors.New("stream playlist does not contain an encryption key")
			}
			keyURL, err := url.Parse(segment.Key.URI)
			if err != nil {
				return nil, nil, err
			}
			keyReq, err := http.NewRequestWithContext(app.ctx, http.MethodGet, playlistURL.ResolveReference(keyURL).String(), nil)
			if err != nil {
				return nil, nil, err
			}
			keyResp, err := downloadHTTPClient.Do(keyReq)
			if err != nil {
				return nil, nil, err
			}
			if keyResp.StatusCode != http.StatusOK {
				_ = keyResp.Body.Close()
				return nil, nil, fmt.Errorf("get stream key failed with status code: %d", keyResp.StatusCode)
			}
			keyBytes, err := io.ReadAll(keyResp.Body)
			_ = keyResp.Body.Close()
			if err != nil {
				return nil, nil, fmt.Errorf("read stream key: %v", err)
			}
			if len(keyBytes) != 16 && len(keyBytes) != 24 && len(keyBytes) != 32 {
				return nil, nil, fmt.Errorf("invalid AES key length: %d", len(keyBytes))
			}
			ivBytes, err := hex.DecodeString(strings.TrimPrefix(segment.Key.IV, "0x"))
			if err != nil {
				return nil, nil, fmt.Errorf("decode stream iv: %v", err)
			}
			if len(ivBytes) != aes.BlockSize {
				return nil, nil, fmt.Errorf("invalid AES IV length: %d", len(ivBytes))
			}
			streamKey.Value = keyBytes
			streamKey.IV = ivBytes
		}
		segmentURL, err := url.Parse(segment.URI)
		if err != nil {
			return nil, nil, err
		}
		segments = append(segments, playlistURL.ResolveReference(segmentURL).String())
	}

	return &segments, &streamKey, nil
}

func decryptSegment(segment []byte, key StreamKey) ([]byte, error) {
	block, err := aes.NewCipher(key.Value)
	if err != nil {
		return nil, err
	}
	if len(key.IV) != block.BlockSize() {
		return nil, fmt.Errorf("invalid IV length: %d", len(key.IV))
	}
	if len(segment) == 0 || len(segment)%block.BlockSize() != 0 {
		return nil, fmt.Errorf("invalid encrypted segment length: %d", len(segment))
	}
	cbc := cipher.NewCBCDecrypter(block, key.IV)
	decrypted := make([]byte, len(segment))
	cbc.CryptBlocks(decrypted, segment)
	padding := int(decrypted[len(decrypted)-1])
	if padding == 0 || padding > block.BlockSize() || padding > len(decrypted) {
		return nil, errors.New("invalid PKCS#7 padding")
	}
	for _, value := range decrypted[len(decrypted)-padding:] {
		if int(value) != padding {
			return nil, errors.New("invalid PKCS#7 padding")
		}
	}
	return decrypted[:len(decrypted)-padding], nil
}

func (app *application) downloadSegments(path string, segmentUrls []string, key StreamKey, pbPrefix string) (string, error) {
	tempFileName := uuid.New().String()
	path = filepath.Join(path, tempFileName)
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return "", err
	}
	completed := false
	defer func() {
		_ = file.Close()
		if !completed {
			_ = os.Remove(path)
		}
	}()

	var bar *mpb.Bar
	var start time.Time
	if pbPrefix != "" {
		start = time.Now()
		total := len(segmentUrls)
		bar = app.pbp.AddBar(int64(total), ProgressBarOptions(pbPrefix)...)
	}

	for _, segmentUrl := range segmentUrls {
		req, err := http.NewRequestWithContext(app.ctx, http.MethodGet, segmentUrl, nil)
		if err != nil {
			return "", err
		}
		resp, err := downloadHTTPClient.Do(req)
		if err != nil {
			return "", err
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			return "", errors.New(resp.Status)
		}
		segBytes, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			return "", err
		}
		decSegBytes, err := decryptSegment(segBytes, key)
		if err != nil {
			return "", err
		}
		_, err = file.Write(decSegBytes)
		if err != nil {
			return "", err
		}
		if bar != nil {
			bar.EwmaIncrInt64(1, time.Since(start))
		}
	}
	if err = file.Close(); err != nil {
		return "", err
	}
	completed = true
	return path, nil
}

func remuxToM4A(input, output string) error {
	cmd := exec.Command("ffmpeg",
		"-i", input,
		"-map_metadata", "-1",
		"-c:a", "copy",
		output,
	)
	err := cmd.Run()
	if err != nil {
		return fmt.Errorf("ffmpeg: %w", err)
	}
	return nil
}
