package api

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

const maxMetaPickerStream = 256 << 20
const metaPickerIdle = 30 * time.Second

var errMetaPickerRead = errors.New("Couldn't read the selected file stream.")
var errMetaPickerIdle = errors.New("The selected file stopped transferring. Choose it again from Downloads.")
var errMetaPickerSize = errors.New("This file is too large to read as a stream. Save it to Downloads and choose the saved file.")
var errMetaPickerStorage = errors.New("Couldn't prepare the selected file. Free some temporary storage and try again.")

// A Storage Access Framework provider can return a pipe even for a ZIP.
// Keep ordinary seekable descriptors on the direct path. For a stream, copy
// to an anonymous private file before running any archive parse or write.
func stageMetaPickerStream(ctx context.Context, source *os.File, cache string, limit int64, idle time.Duration) (*os.File, error) {
	if _, err := source.Seek(0, io.SeekCurrent); err == nil {
		return source, nil
	} else if !errors.Is(err, unix.ESPIPE) {
		return nil, errMetaPickerRead
	}
	stage, err := os.CreateTemp(cache, "meta-picker-*")
	if err != nil {
		return nil, errMetaPickerStorage
	}
	if err = os.Remove(stage.Name()); err != nil {
		stage.Close()
		return nil, errMetaPickerStorage
	}
	if err = copyMetaPickerStream(ctx, stage, source, limit, idle); err != nil {
		stage.Close()
		return nil, err
	}
	if _, err = stage.Seek(0, io.SeekStart); err != nil {
		stage.Close()
		return nil, errMetaPickerStorage
	}
	return stage, nil
}

func copyMetaPickerStream(ctx context.Context, dest io.Writer, source *os.File, limit int64, idle time.Duration) error {
	fds := []unix.PollFd{{Fd: int32(source.Fd()), Events: unix.POLLIN}}
	buf := make([]byte, 64<<10)
	deadline := time.Now().Add(idle)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		left := time.Until(deadline)
		n, err := unix.Poll(fds, int(max(1, min(left, 200*time.Millisecond)/time.Millisecond)))
		if errors.Is(err, unix.EINTR) || (err == nil && n == 0) {
			// Only a stream with nothing to read is idle: the app may have been suspended past
			// the deadline while data was waiting.
			if left <= 0 {
				return errMetaPickerIdle
			}
			continue
		}
		if err != nil || fds[0].Revents&(unix.POLLIN|unix.POLLHUP) == 0 {
			return errMetaPickerRead
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		read, err := source.Read(buf[:min(int64(len(buf)), limit+1)])
		if int64(read) > limit {
			return errMetaPickerSize
		}
		if read > 0 {
			if written, writeErr := dest.Write(buf[:read]); writeErr != nil || written != read {
				return errMetaPickerStorage
			}
			limit -= int64(read)
			deadline = time.Now().Add(idle)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return errMetaPickerRead
		}
	}
}
