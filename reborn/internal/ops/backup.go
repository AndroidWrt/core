// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package ops

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/services"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// Backup / restore (mirrors LuCI "System → Backup / Flash Firmware").
// Backup contents = every file under etc/: config.json, SSH host keys and authorized keys, profile/banner and any files the user put there,
// equivalent to sysupgrade -b archiving /etc/config and other config files.

const (
	maxBackupSize  = 16 << 20
	maxBackupFile  = 4 << 20
	maxBackupFiles = 512
)

func pendingRestore() string { return filepath.Join(sys.RunDir, "restore.tar.gz") }

func writeBackup(w io.Writer) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	err := filepath.WalkDir(sys.EtcDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(sys.Base, p)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !d.IsDir() && (!info.Mode().IsRegular() || strings.HasSuffix(p, ".tmp")) {
			return nil
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if d.IsDir() {
			hdr.Name += "/"
		}
		hdr.Uname, hdr.Gname, hdr.Uid, hdr.Gid = "root", "root", 0, 0
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
	if err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

type backupEntry struct {
	name string
	dir  bool
	mode os.FileMode
	data []byte
}

var errBackup = errors.New("invalid backup archive")

// readBackup parses and validates a backup: only regular files and directories under etc/ are accepted, size and count are limited, and a parsable config.json is required
func readBackup(b []byte) ([]backupEntry, error) {
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errBackup, err)
	}
	tr := tar.NewReader(gz)
	var out []backupEntry
	total, hasCfg := 0, false
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", errBackup, err)
		}
		name := path.Clean(strings.TrimPrefix(hdr.Name, "./"))
		if name != "etc" && !strings.HasPrefix(name, "etc/") || strings.Contains(name, "..") {
			return nil, fmt.Errorf("%w: unexpected path %q", errBackup, hdr.Name)
		}
		if len(out) >= maxBackupFiles {
			return nil, fmt.Errorf("%w: too many files", errBackup)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			out = append(out, backupEntry{name: name, dir: true})
		case tar.TypeReg:
			if hdr.Size > maxBackupFile || total+int(hdr.Size) > maxBackupSize {
				return nil, fmt.Errorf("%w: %s is too large", errBackup, name)
			}
			data, err := io.ReadAll(io.LimitReader(tr, maxBackupFile+1))
			if err != nil {
				return nil, fmt.Errorf("%w: %v", errBackup, err)
			}
			total += len(data)
			if name == "etc/config.json" {
				var probe map[string]json.RawMessage
				if err := json.Unmarshal(data, &probe); err != nil {
					return nil, fmt.Errorf("%w: config.json: %v", errBackup, err)
				}
				hasCfg = true
			}
			out = append(out, backupEntry{name: name, mode: os.FileMode(hdr.Mode).Perm(), data: data})
		default:
			return nil, fmt.Errorf("%w: %s is not a regular file", errBackup, name)
		}
	}
	if !hasCfg {
		return nil, fmt.Errorf("%w: etc/config.json is missing", errBackup)
	}
	return out, nil
}

// autoBackup saves a copy of the current config before a restore / reset, keeping only the 5 most recent
func autoBackup(reason string) {
	os.MkdirAll(sys.AutoBackupDir, 0700)
	p := filepath.Join(sys.AutoBackupDir, fmt.Sprintf("auto-%s-%s.tar.gz", time.Now().Format("20060102-150405"), reason))
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		log.Printf("backup: %v", err)
		return
	}
	err = writeBackup(f)
	f.Close()
	if err != nil {
		log.Printf("backup: %v", err)
		os.Remove(p)
		return
	}
	old, _ := filepath.Glob(filepath.Join(sys.AutoBackupDir, "auto-*.tar.gz"))
	sort.Strings(old)
	for len(old) > 5 {
		os.Remove(old[0])
		old = old[1:]
	}
	log.Printf("backup: saved current configuration to %s", p)
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// ---- HTTP ----

func HBackup(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	if err := writeBackup(&buf); err != nil {
		httpx.FailCode(w, 500, "backup_failed", err.Error())
		return
	}
	name := fmt.Sprintf("backup-%s-%s.tar.gz", unsafeName.ReplaceAllString(config.Get().System.Hostname, "_"), time.Now().Format("2006-01-02"))
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Write(buf.Bytes())
}

// HRestoreCheck step one: upload and validate, return the file list, and restore only after confirmation (LuCI's "Apply backup?" dialog)
func HRestoreCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailCode(w, 405, "bad_request", "method")
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, maxBackupSize+1))
	if err != nil || len(b) > maxBackupSize {
		httpx.FailCode(w, 400, "backup_invalid", "archive too large")
		return
	}
	entries, err := readBackup(b)
	if err != nil {
		httpx.FailErr(w, 400, "backup_invalid", err)
		return
	}
	if err := os.WriteFile(pendingRestore(), b, 0600); err != nil {
		httpx.FailCode(w, 500, "restore_failed", err.Error())
		return
	}
	var files []string
	for _, e := range entries {
		if !e.dir {
			files = append(files, e.name)
		}
	}
	httpx.OK(w, map[string]interface{}{"files": files})
}

func HRestoreApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailCode(w, 405, "bad_request", "method")
		return
	}
	b, err := os.ReadFile(pendingRestore())
	if err != nil {
		httpx.FailCode(w, 400, "backup_invalid", "no uploaded archive")
		return
	}
	entries, err := readBackup(b)
	if err != nil {
		httpx.FailErr(w, 400, "backup_invalid", err)
		return
	}
	autoBackup("restore")
	for _, e := range entries {
		dst := filepath.Join(sys.Base, filepath.FromSlash(e.name))
		if e.dir {
			os.MkdirAll(dst, 0755)
			continue
		}
		os.MkdirAll(filepath.Dir(dst), 0755)
		mode := e.mode
		if mode == 0 {
			mode = 0644
		}
		if err := os.WriteFile(dst+".tmp", e.data, mode); err == nil {
			err = os.Rename(dst+".tmp", dst)
		}
		if err != nil {
			httpx.FailCode(w, 500, "restore_failed", err.Error())
			return
		}
	}
	os.Remove(pendingRestore())
	os.Chmod(sys.SSHDir(), 0700)
	os.Chmod(sys.CfgPath, 0600)
	c := config.Load()
	services.SSHReload(c)
	config.Apply(c)
	log.Printf("backup: configuration restored (%d entries)", len(entries))
	httpx.Result(w, "restored", nil)
}

// HReset factory reset (LuCI "Perform reset"): clears the config and authorized keys, keeps the host keys so clients don't complain about a changed host fingerprint
func HReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailCode(w, 405, "bad_request", "method")
		return
	}
	autoBackup("reset")
	for _, p := range []string{sys.CfgPath, sys.AuthKeysPath(), sys.ProfilePath(), sys.BannerPath()} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			httpx.FailCode(w, 500, "reset_failed", err.Error())
			return
		}
	}
	c := config.Load()
	config.Save(c)
	httpx.ClearSessions()
	services.WriteShellFiles()
	config.Apply(c)
	log.Printf("backup: configuration reset to defaults")
	httpx.Result(w, "reset_done", nil)
}
