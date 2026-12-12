package streams

import (
	"bufio"
	"errors"
	"net/http"
	"os"
	"time"

	"go.laravel.com/web"

	"app/internal/store"
	"app/services"
)

// DeploymentLog streams a deployment's log file over Server-Sent Events using Laravel Go's
// native web.EventStream, ending with a "done" event once the deployment finishes.
func DeploymentLog(r *web.Request) *web.Response {
	id := r.PathValue("id")
	st := services.Store(r)
	if err := st.InOrg(r, store.KindDeployment, id); errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}
	dep, err := st.GetDeployment(r, id)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return (web.EventStream{
		KeepAlive:       15 * time.Second,
		WithoutEndEvent: true,
		Stream: func(send func(web.Event) error) error {
			var offset int64
			for {
				if dep.LogPath != "" {
					nextOffset, err := streamNewLines(dep.LogPath, offset, send)
					if err != nil {
						return err
					}
					offset = nextOffset
				}

				if dep.Finished() {
					return send(web.Event{Name: "done", Data: dep.Status})
				}

				select {
				case <-r.Context().Done():
					return nil
				case <-time.After(250 * time.Millisecond):
				}

				updated, err := st.GetDeployment(r, id)
				if err != nil {
					return send(web.Event{Name: "done", Data: dep.Status})
				}
				dep = updated
			}
		},
	}).Response()
}

func streamNewLines(path string, offset int64, send func(web.Event) error) (int64, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return offset, nil
	}
	if err != nil {
		return offset, err
	}
	defer f.Close()

	if offset > 0 {
		if _, err := f.Seek(offset, 0); err != nil {
			return offset, err
		}
	}

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		if err := send(web.Event{Name: "log", Data: scanner.Text()}); err != nil {
			return offset, err
		}
	}
	if err := scanner.Err(); err != nil {
		return offset, err
	}

	pos, err := f.Seek(0, 1)
	if err != nil {
		return offset, nil
	}
	return pos, nil
}
