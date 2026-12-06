package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// The operator side: commands that need bkn's ADMIN token. They run from the command line
// and read the token from a file (BKN_DRIVE_ADMIN_TOKEN_FILE, mode 0600), never from an
// argument or the environment, and the web server never holds it.

func adminToken() (string, error) {
	path := os.Getenv("BKN_DRIVE_ADMIN_TOKEN_FILE")
	if path == "" {
		return "", errors.New("BKN_DRIVE_ADMIN_TOKEN_FILE is not set: point it at a file holding bkn's admin token (mode 600)")
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("admin token file: %w", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("%s is mode %o; it must be 600", path, info.Mode().Perm())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	tok := strings.TrimSpace(string(raw))
	if tok == "" {
		return "", errors.New("the admin token file is empty")
	}
	return tok, nil
}

// adminDo sends one request to bkn with the admin token and decodes the JSON answer.
func adminDo(method, path string, body any, out any) error {
	tok, err := adminToken()
	if err != nil {
		return err
	}
	var rd io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, strings.TrimSuffix(bknBase(), "/")+path, rd)
	req.Header.Set("Authorization", "Bearer "+tok)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("bkn is unreachable at %s: %w", bknBase(), err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 400 {
		return decodeErr(resp.StatusCode, raw)
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// ---- bkn-drive config ----------------------------------------------------------

func handleConfigCmd(args []string) {
	if len(args) == 0 {
		die(ExitMissingArg, "missing_argument", "config needs a subcommand: get | set key=value ...", "bkn-drive config get")
	}
	switch args[0] {
	case "get":
		cfg, err := fetchConfig(strings.TrimSuffix(bknBase(), "/"))
		if err != nil {
			die(ExitExternal, "bkn_error", err.Error(), "check BKN_URL")
		}
		emit(map[string]any{"ok": true, "config": cfg, "enforced_password_min": cfg.effectiveMin(), "bkn_password_floor": bknPasswordFloor})
	case "set":
		cfg, err := fetchConfig(strings.TrimSuffix(bknBase(), "/"))
		if err != nil {
			die(ExitExternal, "bkn_error", err.Error(), "check BKN_URL")
		}
		if len(args) < 2 {
			die(ExitMissingArg, "missing_argument", "config set needs key=value pairs", "bkn-drive config set password_min=10")
		}
		for _, kv := range args[1:] {
			k, v, ok := strings.Cut(kv, "=")
			if !ok {
				die(ExitMissingArg, "invalid_argument", "expected key=value, got "+kv, "bkn-drive config set password_min=10")
			}
			switch k {
			case "password_min":
				n, err := strconv.Atoi(v)
				if err != nil {
					die(ExitMissingArg, "invalid_argument", "password_min must be a number", "password_min=10")
				}
				cfg.PasswordMin = n
			case "revoke_other_sessions":
				b, err := strconv.ParseBool(v)
				if err != nil {
					die(ExitMissingArg, "invalid_argument", "revoke_other_sessions must be true or false", "revoke_other_sessions=true")
				}
				cfg.RevokeOtherSessions = b
			default:
				die(ExitMissingArg, "unknown_setting", "unknown setting "+k+" (password_min, revoke_other_sessions)", "bkn-drive config get")
			}
		}
		if err := cfg.validate(); err != nil {
			die(ExitMissingArg, "invalid_setting", err.Error(), "bkn-drive config set password_min=10")
		}
		if err := writeConfig(cfg); err != nil {
			die(ExitExternal, "bkn_error", err.Error(), "check BKN_DRIVE_ADMIN_TOKEN_FILE")
		}
		emit(map[string]any{"ok": true, "config": cfg, "enforced_password_min": cfg.effectiveMin(), "note": "the web server picks it up within 30 seconds"})
	default:
		die(ExitUnknownCommand, "unknown_command", "unknown config subcommand "+args[0], "bkn-drive config get")
	}
}

// writeConfig stores the policy as a public entry in bkn (admin token required).
func writeConfig(cfg driveConfig) error {
	if err := cfg.validate(); err != nil {
		return err
	}
	raw, _ := json.Marshal(cfg)
	return adminDo("POST", "/v1/kv/"+configKey, map[string]any{
		"value": string(raw), "type": "string", "public": true,
		"description": "bkn-drive instance policy shared by the web server and bkn's scripts",
	}, nil)
}
