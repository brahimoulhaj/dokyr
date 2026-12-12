package selfbackup

import (
	"context"
	"io"
	"log/slog"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"app/internal/storage"
	"app/internal/store"
	"github.com/minio/minio-go/v7"
)

func TestPanelBackupOnRustFS(t *testing.T) {
	if testing.Short() {
		t.Skip("requires Docker")
	}
	const image = "rustfs/rustfs:1.0.0-rc.6"
	if err := exec.Command("docker", "image", "inspect", image).Run(); err != nil {
		t.Skip("local RustFS image unavailable")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", "run", "--rm", "-d", "-p", "127.0.0.1::9000", "-e", "RUSTFS_ACCESS_KEY=testadmin", "-e", "RUSTFS_SECRET_KEY=temporary-test-key", "-e", "RUSTFS_VOLUMES=/data", "-e", "RUSTFS_CONSOLE_ENABLE=false", image).Output()
	if err != nil {
		t.Fatal(err)
	}
	id := strings.TrimSpace(string(out))
	t.Cleanup(func() {
		if err := exec.Command("docker", "rm", "-f", id).Run(); err != nil {
			t.Error(err)
		}
	})
	addr, err := exec.CommandContext(ctx, "docker", "port", id, "9000/tcp").Output()
	if err != nil {
		t.Fatal(err)
	}
	in := store.S3Input{S3Connection: store.S3Connection{Name: "test", Endpoint: strings.TrimSpace(string(addr)), Region: "us-east-1", AccessKey: "testadmin", PathStyle: true, Bucket: "panel"}, SecretKey: "temporary-test-key"}
	client, err := storage.Client(in)
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := client.ListBuckets(ctx); err == nil {
			break
		} else if ctx.Err() != nil {
			t.Fatal(err)
		}
		time.Sleep(300 * time.Millisecond)
	}
	if err := client.MakeBucket(ctx, in.Bucket, minio.MakeBucketOptions{}); err != nil {
		t.Fatal(err)
	}
	_, st, _, dir := setup(t)
	svc := New(st, slog.New(slog.DiscardHandler), "test", dir, filepath.Join(dir, "secret.key"))
	conn, err := st.CreateS3Connection(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetPanelBackupConfig(ctx, store.PanelBackupConfig{S3ConnectionID: conn.ID, Schedule: "0 3 * * *", Keep: 14, Passphrase: passphrase}); err != nil {
		t.Fatal(err)
	}
	obj, err := svc.Run(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	files, err := svc.List(ctx)
	if err != nil || len(files) != 1 || files[0].Name != obj.Name || files[0].Size <= 0 {
		t.Fatalf("list: %+v %v", files, err)
	}
	body, err := svc.Download(ctx, obj.Name)
	if err != nil {
		t.Fatal(err)
	}
	n, err := io.Copy(io.Discard, body)
	body.Close()
	if err != nil || n != obj.Size {
		t.Fatalf("download: %d bytes, %v", n, err)
	}
	if _, err := svc.Inspect(ctx, obj.Name, passphrase); err != nil {
		t.Fatal(err)
	}
}
