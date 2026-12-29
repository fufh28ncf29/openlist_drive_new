package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

var ErrDuplicate = errors.New("duplicate site")

type Site struct {
	ID            string `json:"id"`
	Rev           string `json:"rev"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Base          string `json:"baseUrl"`
	Online        bool   `json:"online"`
	Authenticated bool   `json:"authenticated"`
	Locked        string `json:"readOnlyPaths"`
	Account       string `json:"-"`
}

func (s *Store) Sites(ctx context.Context) ([]Site, error) {
	if err := s.acquire(ctx); err != nil {
		return nil, err
	}
	defer func() { <-s.gate }()
	rows, err := s.query("SELECT s.id,s.rev,s.name,s.base,s.account,r.body FROM sites s LEFT JOIN records r ON r.bucket='site-policy' AND r.id=s.id ORDER BY s.name,s.id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Site{}
	for rows.Next() {
		v := Site{Kind: "remote"}
		var policy []byte
		if err := rows.Scan(&v.ID, &v.Rev, &v.Name, &v.Base, &v.Account, &policy); err != nil {
			return nil, err
		}
		if policy != nil {
			var cfg sitePolicy
			if err := json.Unmarshal(policy, &cfg); err != nil {
				return nil, err
			}
			v.Locked = cfg.Locked
			if cfg.Kind == "webdav" {
				v.Kind = cfg.Kind
			}
		}
		if v.ID == "local" {
			v.Kind = "embedded"
			v.Base = ""
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type sitePolicy struct {
	Kind   string
	Locked string
}

// SaveSite invalidates all snapshots atomically on endpoint or identity change.
func (s *Store) SaveSite(ctx context.Context, v Site, remove bool, session ...[]byte) (Site, error) {
	err := s.write(ctx, func(tx *sql.Tx) error {
		if remove {
			if _, err := tx.Exec("DELETE FROM records WHERE bucket='site-policy' AND id=?", v.ID); err != nil {
				return err
			}
		} else if err := putValue(tx, "site-policy", v.ID, sitePolicy{v.Kind, v.Locked}); err != nil {
			return err
		}
		if remove || len(session) > 0 {
			if _, err := tx.Exec("DELETE FROM records WHERE bucket='vault' AND id=?", v.ID); err != nil {
				return err
			}
			if !remove && len(session) > 0 && len(session[0]) != 0 {
				if err := putValue(tx, "vault", v.ID, session[0]); err != nil {
					return err
				}
			}
		}
		if remove {
			if _, err := tx.Exec("DELETE FROM records WHERE bucket LIKE ?", "data:"+v.ID+":%"); err != nil {
				return err
			}
			result, err := tx.Exec("DELETE FROM sites WHERE id=? AND rev=?", v.ID, v.Rev)
			if err != nil {
				return err
			}
			if n, _ := result.RowsAffected(); n != 1 {
				return ErrRevision
			}
			return nil
		}
		var exists bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM sites WHERE base=? AND id<>?)", v.Base, v.ID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrDuplicate
		}
		if v.Rev == "" {
			_, err := tx.Exec("INSERT INTO sites(id,name,base,account) VALUES(?,?,?,?)", v.ID, v.Name, v.Base, v.Account)
			v.Rev = "1"
			return err
		}
		var reset bool
		if err := tx.QueryRow("SELECT base<>? OR account<>? FROM sites WHERE id=? AND rev=?", v.Base, v.Account, v.ID, v.Rev).Scan(&reset); err != nil {
			return err
		}
		if reset {
			if _, err := tx.Exec("DELETE FROM records WHERE bucket LIKE ?", "data:"+v.ID+":%"); err != nil {
				return err
			}
			if _, err := tx.Exec("DELETE FROM directories WHERE site=?", v.ID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("UPDATE sites SET name=?,base=?,account=?,rev=rev+1,catalog_rev=catalog_rev+? WHERE id=?", v.Name, v.Base, v.Account, reset, v.ID); err != nil {
			return err
		}
		return tx.QueryRow("SELECT rev FROM sites WHERE id=?", v.ID).Scan(&v.Rev)
	})
	return v, err
}
