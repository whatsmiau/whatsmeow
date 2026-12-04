// Copyright (c) 2024 Tulir Asokan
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
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"go.mau.fi/util/fallocate"
	"go.mau.fi/util/retryafter"

	"go.mau.fi/whatsmeow/proto/waMediaTransport"
	"go.mau.fi/whatsmeow/util/cbcutil"
)

type File interface {
	io.Reader
	io.Writer
	io.Seeker
	io.ReaderAt
	io.WriterAt
	Truncate(size int64) error
	Stat() (os.FileInfo, error)
}

// DownloadToFile downloads the attachment from the given protobuf message.
//
// This is otherwise identical to [Download], but writes the attachment to a file instead of returning it as a byte slice.
func (cli *Client) DownloadToFile(ctx context.Context, msg DownloadableMessage, file File) error {
	if cli == nil {
		return ErrClientIsNil
	}
	mediaType := GetMediaType(msg)
	if mediaType == "" {
		return fmt.Errorf("%w %T", ErrUnknownMediaType, msg)
	}
	if len(msg.GetDirectPath()) == 0 {
		return ErrNoURLPresent
	}
	encSHA256 := msg.GetFileEncSHA256()
	mediaKey := msg.GetMediaKey()
	// TODO more proper check for unencrypted media? (also Download)
	if encSHA256 == nil || bytes.Equal(encSHA256, msg.GetFileSHA256()) {
		encSHA256 = nil
		mediaKey = nil
	}
	return cli.DownloadMediaWithPathToFile(
		ctx, msg.GetDirectPath(), encSHA256, msg.GetFileSHA256(), mediaKey,
		mediaType, mediaTypeToMMSType[mediaType], false, file,
	)
}

func (cli *Client) DownloadFBToFile(
	ctx context.Context,
	transport *waMediaTransport.WAMediaTransport_Integral,
	mediaType MediaType,
	file File,
) error {
	return cli.DownloadMediaWithPathToFile(
		ctx, transport.GetDirectPath(), transport.GetFileEncSHA256(), transport.GetFileSHA256(), transport.GetMediaKey(),
		mediaType, mediaTypeToMMSType[mediaType], false, file,
	)
}

func (cli *Client) DownloadMediaWithOnlyPathToFile(ctx context.Context, directPath string, file File) error {
	return cli.DownloadMediaWithPathToFile(ctx, directPath, nil, nil, nil, "", "", true, file)
}

func (cli *Client) DownloadMediaWithPathToFile(
	ctx context.Context,
	directPath string,
	encFileHash, fileHash, mediaKey []byte,
	mediaType MediaType,
	mmsType string,
	allowNoHash bool,
	file File,
) error {
	if !allowNoHash && fileHash == nil {
		fileHash = make([]byte, 32)
	}
	if !strings.HasPrefix(directPath, "/") {
		return fmt.Errorf("media download path does not start with slash: %s", directPath)
	}
	mediaConn, err := cli.refreshMediaConn(ctx, false)
	if err != nil {
		return fmt.Errorf("failed to refresh media connections: %w", err)
	}
	if len(mmsType) == 0 {
		mmsType = mediaTypeToMMSType[mediaType]
	}
	for i, host := range mediaConn.Hosts {
		// TODO omit hash for unencrypted media?
		mediaURL := fmt.Sprintf("https://%s%s&hash=%s&mms-type=%s&__wa-mms=", host.Hostname, directPath, base64.URLEncoding.EncodeToString(encFileHash), mmsType)
		modified, downloadErr := cli.downloadAndDecryptToFile(ctx, mediaURL, mediaKey, mediaType, encFileHash, fileHash, file)
		if downloadErr == nil ||
			errors.Is(downloadErr, ErrInvalidMediaSHA256) ||
			errors.Is(downloadErr, ErrInvalidMediaHMAC) ||
			errors.Is(downloadErr, ErrMediaDownloadFailedWith403) ||
			errors.Is(downloadErr, ErrMediaDownloadFailedWith404) ||
			errors.Is(downloadErr, ErrMediaDownloadFailedWith410) ||
			errors.Is(downloadErr, context.Canceled) {
			return downloadErr
		} else if i >= len(mediaConn.Hosts)-1 {
			return fmt.Errorf("failed to download media from last host: %w", downloadErr)
		}
		if modified {
			if _, resetErr := file.Seek(0, io.SeekStart); resetErr != nil {
				return fmt.Errorf("failed to seek to start of file before trying next media host: %w", resetErr)
			}
			if resetErr := file.Truncate(0); resetErr != nil {
				return fmt.Errorf("failed to truncate file before trying next media host: %w", resetErr)
			}
		}
		cli.Log.Warnf("Failed to download media: %s, trying with next host...", downloadErr)
	}
	return err
}

func (cli *Client) downloadAndDecryptToFile(
	ctx context.Context,
	url string,
	mediaKey []byte,
	appInfo MediaType,
	fileEncSHA256, fileSHA256 []byte,
	file File,
) (modified bool, err error) {
	iv, cipherKey, macKey, _ := getMediaKeys(mediaKey, appInfo)
	hasher := sha256.New()
	var mac []byte
	mac, modified, err = cli.downloadPossiblyEncryptedMediaWithRetriesToFile(ctx, url, fileEncSHA256, file)
	if err != nil {
		return modified, err
	} else if mediaKey == nil && fileEncSHA256 == nil && mac == nil {
		// Unencrypted media, just check the hash and return
		if fileSHA256 == nil {
			return modified, nil
		}
		_, err = file.Seek(0, io.SeekStart)
		if err != nil {
			return modified, fmt.Errorf("failed to seek to start of file: %w", err)
		} else if _, err = io.Copy(hasher, file); err != nil {
			return modified, fmt.Errorf("failed to hash file: %w", err)
		} else if !hmac.Equal(fileSHA256, hasher.Sum(nil)) {
			return modified, ErrInvalidUnencryptedMediaSHA256
		}
		return modified, nil
	} else if err = validateMediaFile(file, iv, macKey, mac); err != nil {
		return modified, err
	} else if _, err = file.Seek(0, io.SeekStart); err != nil {
		return modified, fmt.Errorf("failed to seek to start of file after validating mac: %w", err)
	} else if err = cbcutil.DecryptFile(cipherKey, iv, file); err != nil {
		return modified, fmt.Errorf("failed to decrypt file: %w", err)
	} else if _, err = file.Seek(0, io.SeekStart); err != nil {
		return modified, fmt.Errorf("failed to seek to start of file after decrypting: %w", err)
	} else if _, err = io.Copy(hasher, file); err != nil {
		return modified, fmt.Errorf("failed to hash file: %w", err)
	} else if !hmac.Equal(fileSHA256, hasher.Sum(nil)) {
		return modified, ErrInvalidMediaSHA256
	}
	return modified, nil
}

func (cli *Client) downloadPossiblyEncryptedMediaWithRetriesToFile(ctx context.Context, url string, checksum []byte, file File) (mac []byte, modified bool, err error) {
	for retryNum := range 5 {
		var attemptModified bool
		if checksum == nil {
			_, _, attemptModified, err = cli.downloadMediaToFile(ctx, url, file)
		} else {
			mac, attemptModified, err = cli.downloadEncryptedMediaToFile(ctx, url, checksum, file)
		}
		modified = modified || attemptModified
		if err == nil || !shouldRetryMediaDownload(err) {
			return
		}
		retryDuration := time.Duration(retryNum+1) * time.Second
		if httpErr, ok := errors.AsType[DownloadHTTPError](err); ok {
			retryDuration = retryafter.Parse(httpErr.Response.Header.Get("Retry-After"), retryDuration)
		}
		cli.Log.Warnf("Failed to download media due to network error: %v, retrying in %s...", err, retryDuration)
		if _, seekErr := file.Seek(0, io.SeekStart); seekErr != nil {
			return nil, modified, fmt.Errorf("failed to seek to start of file to retry download: %w", seekErr)
		}
		if attemptModified {
			if resetErr := file.Truncate(0); resetErr != nil {
				return nil, modified, fmt.Errorf("failed to truncate file before retrying download: %w", resetErr)
			}
		}
		select {
		case <-ctx.Done():
			return nil, modified, ctx.Err()
		case <-time.After(retryDuration):
		}
	}
	return
}

func (cli *Client) downloadMediaToFile(ctx context.Context, url string, file io.Writer) (int64, []byte, bool, error) {
	resp, err := cli.doMediaDownloadRequest(ctx, url)
	if err != nil {
		return 0, nil, false, err
	}
	defer resp.Body.Close()
	modified := false
	osFile, ok := file.(*os.File)
	if ok && resp.ContentLength > 0 {
		before, beforeErr := osFile.Stat()
		err = fallocate.Fallocate(osFile, int(resp.ContentLength))
		after, afterErr := osFile.Stat()
		// Fallocate can extend the destination even if the subsequent copy
		// fails before writing any media bytes.
		modified = beforeErr != nil || afterErr != nil || before.Size() != after.Size()
		if err != nil {
			return 0, nil, modified, fmt.Errorf("failed to preallocate file: %w", err)
		}
	}
	hasher := sha256.New()
	n, err := io.Copy(file, io.TeeReader(resp.Body, hasher))
	return n, hasher.Sum(nil), modified || n > 0, err
}

func (cli *Client) downloadEncryptedMediaToFile(ctx context.Context, url string, checksum []byte, file File) ([]byte, bool, error) {
	if len(checksum) != 32 {
		return nil, false, fmt.Errorf("invalid checksum length: expected 32, got %d", len(checksum))
	}
	size, hash, modified, err := cli.downloadMediaToFile(ctx, url, file)
	if err != nil {
		return nil, modified, err
	} else if size <= mediaHMACLength {
		return nil, modified, ErrTooShortFile
	} else if checksum != nil && !hmac.Equal(checksum, hash) {
		return nil, modified, ErrInvalidMediaEncSHA256
	}
	mac := make([]byte, mediaHMACLength)
	_, err = file.ReadAt(mac, size-mediaHMACLength)
	if err != nil {
		return nil, modified, fmt.Errorf("failed to read MAC from file: %w", err)
	}
	err = file.Truncate(size - mediaHMACLength)
	if err != nil {
		return nil, modified, fmt.Errorf("failed to truncate file to remove MAC: %w", err)
	}
	return mac, modified, nil
}

func validateMediaFile(file io.ReadSeeker, iv, macKey, mac []byte) error {
	h := hmac.New(sha256.New, macKey)
	h.Write(iv)
	_, err := file.Seek(0, io.SeekStart)
	if err != nil {
		return fmt.Errorf("failed to seek to start of file: %w", err)
	}
	_, err = io.Copy(h, file)
	if err != nil {
		return fmt.Errorf("failed to hash file: %w", err)
	}
	if !hmac.Equal(h.Sum(nil)[:mediaHMACLength], mac) {
		return ErrInvalidMediaHMAC
	}
	return nil
}
