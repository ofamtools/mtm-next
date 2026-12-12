package serving

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
)

func (e *engine) serveStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	meta := CallContext{
		PaneID: cleanEnvID(os.Getenv("MTM_PANE_ID")),
		TaskID: cleanEnvID(os.Getenv("MTM_TASK_ID")),
	}
	lines, readErr, done := make(chan []byte), make(chan error, 1), make(chan struct{})
	defer close(done)
	go func() {
		reader := bufio.NewReader(in)
		for {
			line, err := reader.ReadBytes('\n')
			if len(bytes.TrimSpace(line)) > 0 {
				select {
				case lines <- line:
				case <-done:
					return
				}
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					err = nil
				}
				readErr <- err
				return
			}
		}
	}()
	var (
		wg   sync.WaitGroup
		wmu  sync.Mutex
		werr error
	)
	defer wg.Wait()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-readErr:
			wg.Wait()
			if err == nil {
				wmu.Lock()
				err = werr
				wmu.Unlock()
			}
			return err
		case line := <-lines:
			wg.Add(1)
			go func(msg []byte) {
				defer wg.Done()
				reply := e.HandleJSONWithContext(ctx, meta, msg)
				if len(reply) == 0 {
					return
				}
				wmu.Lock()
				if werr == nil {
					_, werr = out.Write(append(reply, '\n'))
				}
				wmu.Unlock()
			}(line)
		}
	}
}

func cleanEnvID(raw string) string {
	id := strings.TrimSpace(raw)
	if strings.Contains(id, "${") {
		return ""
	}
	return id
}
