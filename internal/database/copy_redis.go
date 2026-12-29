package database

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"panel/internal/executor"
	"panel/internal/store"
)

// redisDump has redis-cli fetch a snapshot, as a replica would. It goes through a file:
// written straight to the output it would end in a replication marker that a load refuses.
const redisDump = `f=$(mktemp) || exit 1
trap 'rm -f "$f"' EXIT
redis-cli --rdb "$f" >&2 && cat "$f"`

// redisReceive puts a snapshot where Redis looks for one.
const redisReceive = `cat > /data/copy.tmp && chown redis:redis /data/copy.tmp && mv /data/copy.tmp /data/dump.rdb`

func redisInfo(out, key string) string {
	for _, line := range lines(out) {
		if v, ok := strings.CutPrefix(line, key+":"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func checkRedisSource(ctx context.Context, host foreignHost, cid string, src CopySource, in store.DBInstance) (store.DBInstance, error) {
	// No -e: the redis-cli of an older source does not know it.
	out, err := host.ExecOutput(ctx, cid, executor.Command{Args: []string{"redis-cli", "INFO", "server"}, Env: map[string]string{"REDISCLI_AUTH": src.Password}})
	version := redisInfo(out, "redis_version")
	if err != nil || version == "" {
		return in, fmt.Errorf("%w: the source Redis did not accept its password; an app needs it in REDIS_PASSWORD", ErrInvalid)
	}
	number, _, _ := strings.Cut(version, ".")
	major, err := strconv.Atoi(number)
	if err != nil || major < 6 {
		return in, fmt.Errorf("%w: the source must be Redis 6 or newer", ErrInvalid)
	}
	in.DatabaseName, in.Username = redisDatabase, redisUser
	if in.Version == "" {
		in.Version = closest("redis", major, false)
	}
	if target, _ := strconv.Atoi(in.Version); target < major {
		return in, fmt.Errorf("%w: the source runs Redis %d; choose the same version or a newer one", ErrInvalid, major)
	}
	return in, Validate(in)
}

// copyRedis loads a snapshot of the source into the new, empty instance. Its append-only
// file is off meanwhile, and written whole when it is back on: until then a restart would
// find none of the data.
func (s *Service) copyRedis(ctx context.Context, host foreignHost, cid string, d store.DBInstance, password string, src CopySource) error {
	spool, err := spoolDump(ctx, host, cid, executor.Command{Args: []string{"sh", "-c", redisDump}, Env: map[string]string{"REDISCLI_AUTH": src.Password}})
	if err != nil {
		return err
	}
	defer spool.Close()
	rdb, err := gzip.NewReader(spool)
	if err != nil {
		return errors.New("Copy failed: the dump could not be read back")
	}
	name := runtimeName(d)
	failed := errors.New("Copy failed while loading the data; the source is unchanged. Delete this database server and copy again")
	if err := s.ex.Exec(ctx, name, redisCommand(password, "CONFIG", "SET", "appendonly", "no")); err != nil {
		return failed
	}
	if err := host.ExecStream(ctx, name, executor.Command{Args: []string{"sh", "-c", redisReceive}}, rdb, io.Discard); err != nil {
		return failed
	}
	if err := s.ex.Exec(ctx, name, redisCommand(password, "DEBUG", "RELOAD", "NOSAVE")); err != nil {
		return failed
	}
	if err := s.ex.Exec(ctx, name, redisCommand(password, "CONFIG", "SET", "appendonly", "yes")); err != nil {
		return failed
	}
	for {
		out, err := host.ExecOutput(ctx, name, redisCommand(password, "INFO", "persistence"))
		if err != nil {
			return failed
		}
		if redisInfo(out, "aof_enabled") == "1" && redisInfo(out, "aof_rewrite_in_progress") == "0" && redisInfo(out, "aof_rewrite_scheduled") == "0" {
			if redisInfo(out, "aof_last_bgrewrite_status") != "ok" {
				return errors.New("Copy failed: the data could not be written to disk; check the free disk space, delete this database server and copy again")
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return failed
		case <-time.After(s.Poll):
		}
	}
}
