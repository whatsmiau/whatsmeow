// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/util/cbcutil"
	waLog "go.mau.fi/whatsmeow/util/log"
)

func TestDownloadMediaRetriesNextHostAfterCiphertextHashMismatch(t *testing.T) {
	mediaKey, validBody, encHash, fileHash, plaintext := makeEncryptedMediaFixture(t)
	invalidBody := append([]byte(nil), validBody...)
	invalidBody[0] ^= 0xff

	for _, test := range []struct {
		name   string
		toFile bool
		allBad bool
	}{
		{name: "memory recovers from alternate host"},
		{name: "memory fails when all hosts are invalid", allBad: true},
		{name: "file recovers from alternate host", toFile: true},
		{name: "file fails when all hosts are invalid", toFile: true, allBad: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			host2Body := validBody
			if test.allBad {
				host2Body = invalidBody
			}
			client, requestCounts := newMediaDownloadTestClient(t, map[string][]byte{
				"host1.test": invalidBody,
				"host2.test": host2Body,
			})

			var err error
			if test.toFile {
				file, createErr := os.CreateTemp(t.TempDir(), "media-download-*.bin")
				if createErr != nil {
					t.Fatal(createErr)
				}
				defer file.Close()

				err = client.DownloadMediaWithPathToFile(
					context.Background(), "/media.enc?", encHash, fileHash, mediaKey,
					MediaImage, "image", false, file,
				)
				if test.allBad {
					if !errors.Is(err, ErrInvalidMediaEncSHA256) {
						t.Fatalf("expected ciphertext hash error, got %v", err)
					}
				} else {
					if err != nil {
						t.Fatalf("download failed: %v", err)
					}
					if _, err = file.Seek(0, io.SeekStart); err != nil {
						t.Fatal(err)
					}
					got, readErr := io.ReadAll(file)
					if readErr != nil {
						t.Fatal(readErr)
					}
					if !bytes.Equal(got, plaintext) {
						t.Fatalf("file contains %q, want %q", got, plaintext)
					}
				}
			} else {
				var got []byte
				got, err = client.DownloadMediaWithPath(
					context.Background(), "/media.enc?", encHash, fileHash, mediaKey,
					MediaImage, "image", false,
				)
				if test.allBad {
					if !errors.Is(err, ErrInvalidMediaEncSHA256) {
						t.Fatalf("expected ciphertext hash error, got %v", err)
					}
				} else {
					if err != nil {
						t.Fatalf("download failed: %v", err)
					}
					if !bytes.Equal(got, plaintext) {
						t.Fatalf("download returned %q, want %q", got, plaintext)
					}
				}
			}

			if requestCounts["host1.test"] != 1 || requestCounts["host2.test"] != 1 {
				t.Fatalf("expected one request per host, got %#v", requestCounts)
			}
		})
	}
}

func TestDownloadMediaDoesNotRetryNextHostAfterHMACMismatch(t *testing.T) {
	mediaKey, validBody, _, fileHash, _ := makeEncryptedMediaFixture(t)
	badMACBody := append([]byte(nil), validBody...)
	badMACBody[len(badMACBody)-1] ^= 0xff
	badEncHash := sha256.Sum256(badMACBody)
	client, requestCounts := newMediaDownloadTestClient(t, map[string][]byte{
		"host1.test": badMACBody,
		"host2.test": validBody,
	})

	_, err := client.DownloadMediaWithPath(
		context.Background(), "/media.enc?", badEncHash[:], fileHash, mediaKey,
		MediaImage, "image", false,
	)
	if !errors.Is(err, ErrInvalidMediaHMAC) {
		t.Fatalf("expected HMAC error, got %v", err)
	}
	if requestCounts["host1.test"] != 1 || requestCounts["host2.test"] != 0 {
		t.Fatalf("HMAC mismatch should stop after first host, got %#v", requestCounts)
	}
}

func makeEncryptedMediaFixture(t *testing.T) (mediaKey, body, encHash, fileHash, plaintext []byte) {
	t.Helper()
	mediaKey = bytes.Repeat([]byte{0x42}, 32)
	plaintext = []byte("verified media payload")
	iv, cipherKey, macKey, _ := getMediaKeys(mediaKey, MediaImage)
	ciphertext, err := cbcutil.Encrypt(cipherKey, iv, plaintext)
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, macKey)
	mac.Write(iv)
	mac.Write(ciphertext)
	body = append(append([]byte(nil), ciphertext...), mac.Sum(nil)[:mediaHMACLength]...)
	encHashSum := sha256.Sum256(body)
	fileHashSum := sha256.Sum256(plaintext)
	return mediaKey, body, encHashSum[:], fileHashSum[:], plaintext
}

func newMediaDownloadTestClient(t *testing.T, bodies map[string][]byte) (*Client, map[string]int) {
	t.Helper()
	requestCounts := make(map[string]int)
	transport := mediaDownloadRoundTripper(func(req *http.Request) (*http.Response, error) {
		host := req.URL.Hostname()
		body, ok := bodies[host]
		if !ok {
			return nil, fmt.Errorf("unexpected media host %q", host)
		}
		requestCounts[host]++
		return &http.Response{
			StatusCode:    http.StatusOK,
			Header:        make(http.Header),
			Body:          io.NopCloser(bytes.NewReader(body)),
			ContentLength: int64(len(body)),
			Request:       req,
		}, nil
	})
	return &Client{
		mediaHTTP: &http.Client{Transport: transport},
		mediaConnCache: &MediaConn{
			FetchedAt: time.Now(),
			TTL:       60,
			Hosts: []MediaConnHost{
				{Hostname: "host1.test"},
				{Hostname: "host2.test"},
			},
		},
		Log: waLog.Noop,
	}, requestCounts
}

type mediaDownloadRoundTripper func(*http.Request) (*http.Response, error)

func (rt mediaDownloadRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return rt(req)
}
