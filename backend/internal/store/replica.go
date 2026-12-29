package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"
)

type ReplicaPath struct {
	Site string `json:"siteId"`
	Path string `json:"path"`
}
type ReplicaInput struct {
	Enabled bool        `json:"enabled"`
	Device  string      `json:"deviceId"`
	Root    ReplicaPath `json:"root"`
	Scopes  []string    `json:"scopes"`
}
type Replica struct {
	ReplicaInput
	Rev     string     `json:"rev"`
	Pending string     `json:"pending"`
	Last    *time.Time `json:"lastSuccessAt"`
}
type ReplicaConfig struct {
	Public       Replica
	Owner, Space string
}
type Peer struct {
	Device  string    `json:"deviceId"`
	Through string    `json:"appliedThrough"`
	Seen    time.Time `json:"lastSeenAt"`
}
type Delta struct {
	Device  string          `json:"deviceId"`
	Seq     uint64          `json:"seq"`
	Scope   string          `json:"scope"`
	Key     string          `json:"key"`
	At      time.Time       `json:"at"`
	Deleted bool            `json:"deleted"`
	Value   json.RawMessage `json:"value"`
}
type Preferences struct {
	Parallel int    `json:"parallel"`
	Cache    string `json:"cacheBytes"`
}

func putValue(tx *sql.Tx, bucket, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT OR REPLACE INTO records(bucket,id,body) VALUES(?,?,?)", bucket, key, b)
	return err
}
func readValue(tx *sql.Tx, bucket, key string, v any) error {
	var b []byte
	err := tx.QueryRow("SELECT body FROM records WHERE bucket=? AND id=?", bucket, key).Scan(&b)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
func outbox(tx *sql.Tx, scope, key string, value any, deleted bool, site string) error {
	var cfg ReplicaConfig
	err := readValue(tx, "replica", "config", &cfg)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	r := cfg.Public
	if !r.Enabled || !slices.Contains(r.Scopes, scope) || site != "" && site != r.Root.Site {
		return nil
	}
	var seq uint64
	keySeq := cfg.Space + ":" + r.Device
	if err = readValue(tx, "seq", keySeq, &seq); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	seq++
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	delta := Delta{r.Device, seq, scope, key, time.Now().UTC(), deleted, b}
	if err = putValue(tx, "seq", keySeq, seq); err != nil {
		return err
	}
	if err = putValue(tx, "versions:"+cfg.Space, scope+":"+key, delta); err != nil {
		return err
	}
	return putValue(tx, "out:"+cfg.Space, fmt.Sprintf("%020d", seq), delta)
}

// RecordMetadata is the shared local-edit path. Peer replay deliberately
// bypasses it to avoid producing a second change for the same edit.
func (s *Store) RecordMetadata(ctx context.Context, site, scope, key string, value any, deleted bool) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := putValue(tx, "data:"+site+":"+scope, key, value); err != nil {
			return err
		}
		if deleted {
			if _, err := tx.Exec("DELETE FROM records WHERE bucket=? AND id=?", "data:"+site+":"+scope, key); err != nil {
				return err
			}
		}
		return outbox(tx, scope, key, value, deleted, site)
	})
}

func (s *Store) Replay(ctx context.Context, cfg ReplicaConfig, d Delta) (bool, error) {
	changed := false
	err := s.write(ctx, func(tx *sql.Tx) error {
		var peer Peer
		err := readValue(tx, "peers:"+cfg.Space, d.Device, &peer)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		through, _ := strconv.ParseUint(peer.Through, 10, 64)
		if d.Seq <= through {
			return nil
		}
		if d.Seq != through+1 {
			return ErrRevision
		}
		peer = Peer{d.Device, strconv.FormatUint(d.Seq, 10), time.Now().UTC()}
		if err = putValue(tx, "peers:"+cfg.Space, d.Device, peer); err != nil {
			return err
		}
		if !slices.Contains(cfg.Public.Scopes, d.Scope) {
			return nil
		}
		var current Delta
		id := d.Scope + ":" + d.Key
		err = readValue(tx, "versions:"+cfg.Space, id, &current)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if current.At.After(d.At) || current.At.Equal(d.At) && current.Device >= d.Device {
			return nil
		}
		if d.Scope == "preferences" {
			var v Preferences
			if json.Unmarshal(d.Value, &v) != nil || v.Parallel < 1 || v.Parallel > 128 || d.Deleted || d.Key != "settings" {
				return ErrRevision
			}
			if _, err = strconv.ParseUint(v.Cache, 10, 64); err != nil {
				return err
			}
			if _, err = tx.Exec("UPDATE settings SET parallel=?,cache_bytes=?,rev=rev+1 WHERE id=1", v.Parallel, v.Cache); err != nil {
				return err
			}
		} else {
			c, err := localEntry(tx, cfg.Public.Root.Site, Entry{d.Scope, d.Key, d.Value}, d.Deleted)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrRevision
			}
			if err != nil {
				return err
			}
			if d.Deleted {
				if _, err = tx.Exec("DELETE FROM records WHERE bucket=? AND id=?", c.Bucket, c.ID); err != nil {
					return err
				}
			} else if err = putValue(tx, c.Bucket, c.ID, c.Value); err != nil {
				return err
			}
		}
		changed = true
		return putValue(tx, "versions:"+cfg.Space, id, d)
	})
	return changed, err
}

func (s *Store) ReplicaSettings(ctx context.Context) (ReplicaConfig, error) {
	var cfg ReplicaConfig
	err := s.Load(ctx, "replica", "config", &cfg)
	if errors.Is(err, sql.ErrNoRows) {
		cfg.Public = Replica{ReplicaInput: ReplicaInput{Scopes: []string{}}, Rev: "0", Pending: "0"}
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err = s.acquire(ctx); err != nil {
		return cfg, err
	}
	defer func() { <-s.gate }()
	err = s.conn.QueryRowContext(ctx, "SELECT count(*) FROM records WHERE bucket=?", "out:"+cfg.Space).Scan(&cfg.Public.Pending)
	return cfg, err
}
