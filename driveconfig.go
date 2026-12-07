package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// Instance policy that this server AND bkn's scripts must agree on, kept in ONE place:
// a public entry in bkn's key-value store (readable without a token, writable only with
// the admin token). The web server reads it here; the invitation scripts inside bkn read
// the same entry, so the two cannot disagree about, say, the minimum password length.
//
//	bkn-drive config get
//	bkn-drive config set password_min=10 revoke_other_sessions=true
type driveConfig struct {
	PasswordMin         int  `json:"password_min"`
	RevokeOtherSessions bool `json:"revoke_other_sessions"`
}

const (
	configKey = "drive.config"

	// bkn itself refuses any password shorter than this, on every create and update
	// (auth.MinPasswordLen). A lower setting could never be honoured, so it is refused.
	bknPasswordFloor = 8
	maxPasswordLen   = 256
)

func defaultConfig() driveConfig { return driveConfig{PasswordMin: bknPasswordFloor} }

// validate rejects values that cannot work.
func (c driveConfig) validate() error {
	if c.PasswordMin < bknPasswordFloor {
		return fmt.Errorf("password_min cannot be below %d: bkn rejects shorter passwords (it is a fixed minimum in bkn's auth)", bknPasswordFloor)
	}
	if c.PasswordMin > 128 {
		return errors.New("password_min above 128 is not useful")
	}
	return nil
}

// effectiveMin is what is actually enforced: never below bkn's own floor.
func (c driveConfig) effectiveMin() int {
	if c.PasswordMin < bknPasswordFloor {
		return bknPasswordFloor
	}
	return c.PasswordMin
}

var cfgCache struct {
	sync.Mutex
	at time.Time
	v  driveConfig
	ok bool
}

func resetConfigCache() {
	cfgCache.Lock()
	cfgCache.ok = false
	cfgCache.Unlock()
}

// currentConfig is the policy now, cached for a few seconds. If bkn cannot be reached it
// keeps the last good value, and falls back to the defaults only if there never was one.
func currentConfig() driveConfig {
	cfgCache.Lock()
	defer cfgCache.Unlock()
	if cfgCache.ok && time.Since(cfgCache.at) < 30*time.Second {
		return cfgCache.v
	}
	v, err := fetchConfig(bkn.Base)
	if err != nil {
		if cfgCache.ok {
			return cfgCache.v
		}
		return defaultConfig()
	}
	cfgCache.v, cfgCache.at, cfgCache.ok = v, time.Now(), true
	return v
}

// fetchConfig reads the public entry; a missing entry means "all defaults".
func fetchConfig(base string) (driveConfig, error) {
	cfg := defaultConfig()
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(base + "/v1/kv/" + configKey)
	if err != nil {
		return cfg, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode == http.StatusNotFound {
		return cfg, nil
	}
	if resp.StatusCode != http.StatusOK {
		return cfg, fmt.Errorf("bkn answered %d", resp.StatusCode)
	}
	var out struct {
		Entry struct {
			Value string `json:"value"`
		} `json:"entry"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return cfg, err
	}
	if out.Entry.Value == "" {
		return cfg, nil
	}
	if err := json.Unmarshal([]byte(out.Entry.Value), &cfg); err != nil {
		return defaultConfig(), err
	}
	if cfg.PasswordMin < bknPasswordFloor { // a hand-edited entry must not weaken the policy
		cfg.PasswordMin = bknPasswordFloor
	}
	return cfg, nil
}
