package storageview

import (
	"errors"
	"net/http"
	"strings"

	"go.laravel.com/web"

	"app/internal/objectstore"
	"app/internal/store"
	"app/services"
)

type BucketInput struct {
	Name string `json:"name"`
}

type KeyInput struct {
	Name       string `json:"name"`
	Bucket     string `json:"bucket"`
	Permission string `json:"permission"`
}

type createdKey struct {
	store.S3AccessKey
	SecretKey string `json:"secret_key"`
}

func objects(r *web.Request) (*objectstore.Service, *web.Response) {
	svc := services.From(r)
	if svc == nil || svc.ObjectStore == nil {
		return nil, web.Abortf(http.StatusServiceUnavailable, "built-in storage is not available")
	}
	return svc.ObjectStore, nil
}

// objectsFailure maps the object store's errors to the answers the panel always gave.
func objectsFailure(err error) *web.Response {
	switch {
	case errors.Is(err, objectstore.ErrOff):
		return web.Abortf(http.StatusConflict, "turn the built-in storage on first")
	case errors.Is(err, objectstore.ErrInvalidName), errors.Is(err, objectstore.ErrInvalidKey):
		return web.Abortf(http.StatusUnprocessableEntity, "%s", err.Error())
	case errors.Is(err, objectstore.ErrNotEmpty):
		return web.Abortf(http.StatusConflict, "the bucket still holds objects; empty it first")
	case errors.Is(err, objectstore.ErrNoBucket):
		return web.Abortf(http.StatusUnprocessableEntity, "no such bucket")
	case errors.Is(err, store.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, store.ErrConflict):
		msg := "a bucket with this name exists"
		if m := err.Error(); m != store.ErrConflict.Error() {
			msg = strings.TrimPrefix(m, store.ErrConflict.Error()+": ")
		}
		return web.Abortf(http.StatusConflict, "%s", msg)
	}
	return web.Abortf(http.StatusBadGateway, "the storage did not answer: %s", err.Error())
}

func IndexBuckets(r *web.Request) *web.Response {
	svc, fail := objects(r)
	if fail != nil {
		return fail
	}
	buckets, err := svc.Buckets(r)
	if err != nil {
		return objectsFailure(err)
	}
	return web.JSON(buckets).WithHeader("Cache-Control", "no-store")
}

func StoreBucket(r *web.Request) *web.Response {
	svc, fail := objects(r)
	if fail != nil {
		return fail
	}
	in, err := r.Bind[BucketInput]()
	if err != nil {
		return web.Fail(err)
	}
	if err := svc.CreateBucket(r, strings.TrimSpace(in.Name)); err != nil {
		return objectsFailure(err)
	}
	return web.Created(map[string]string{"name": strings.TrimSpace(in.Name)})
}

func DestroyBucket(r *web.Request) *web.Response {
	svc, fail := objects(r)
	if fail != nil {
		return fail
	}
	if err := svc.DeleteBucket(r, r.PathValue("name")); err != nil {
		return objectsFailure(err)
	}
	return web.NoContent()
}

func IndexKeys(r *web.Request) *web.Response {
	svc, fail := objects(r)
	if fail != nil {
		return fail
	}
	keys, err := svc.AccessKeys(r, "")
	if err != nil {
		return web.Fail(err)
	}
	if keys == nil {
		keys = []store.S3AccessKey{}
	}
	return web.JSON(keys).WithHeader("Cache-Control", "no-store")
}

// StoreKey makes a key for one bucket; its secret is in this answer only.
func StoreKey(r *web.Request) *web.Response {
	svc, fail := objects(r)
	if fail != nil {
		return fail
	}
	in, err := r.Bind[KeyInput]()
	if err != nil {
		return web.Fail(err)
	}
	in.Bucket = strings.TrimSpace(in.Bucket)
	if !isAdmin(r) {
		// A key reads (and, with write, replaces) everything in its bucket: the panel's own
		// backups and the database dumps when the bucket is one a connection uses.
		used, err := bucketBacksConnection(r, svc, in.Bucket)
		if err != nil {
			return web.Fail(err)
		}
		if used {
			return web.Abortf(http.StatusForbidden, "this bucket holds the panel's backups; ask an admin for a key")
		}
	}
	key, secret, err := svc.CreateAccessKey(r, in.Name, in.Bucket, in.Permission)
	if err != nil {
		return objectsFailure(err)
	}
	return web.Created(createdKey{S3AccessKey: key, SecretKey: secret}).WithHeader("Cache-Control", "no-store")
}

// bucketBacksConnection reports whether a bucket of the built-in storage is the panel's own
// or the target of an S3 connection (backups go to those).
func bucketBacksConnection(r *web.Request, svc *objectstore.Service, bucket string) (bool, error) {
	if bucket == objectstore.DefaultBucket {
		return true, nil
	}
	conns, err := services.Store(r).ListS3Connections(r)
	if err != nil {
		return false, err
	}
	for _, c := range conns {
		if c.Bucket == bucket && c.Endpoint == svc.Endpoint() {
			return true, nil
		}
	}
	return false, nil
}

func DestroyKey(r *web.Request) *web.Response {
	svc, fail := objects(r)
	if fail != nil {
		return fail
	}
	if _, err := svc.DeleteAccessKey(r, r.PathValue("id")); err != nil {
		return objectsFailure(err)
	}
	return web.NoContent()
}
