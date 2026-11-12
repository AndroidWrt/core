// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package services

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/firewall"
	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/sys"
	"github.com/creack/pty"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// Built-in SSH server whose behavior mirrors OpenWrt's Dropbear (System → Administration → SSH Access / SSH-Keys).
// No external binaries: the shell runs over a PTY, file transfer over SFTP (scp also uses SFTP by default since OpenSSH 9).

var sshd struct {
	mu      sync.Mutex
	ln      net.Listener
	port    int
	err     string
	signers []ssh.Signer
}

// SSHApply starts/stops the listener from config; existing sessions are not interrupted when the port is unchanged
func SSHApply(c *config.Config) {
	sshd.mu.Lock()
	defer sshd.mu.Unlock()
	want := 0
	if c.SSH.Enabled {
		want = c.SSH.Port
	}
	if sshd.ln != nil && sshd.port == want {
		return
	}
	if sshd.ln != nil {
		sshd.ln.Close()
		sshd.ln, sshd.port = nil, 0
		log.Printf("ssh: stopped")
	}
	sshd.err = ""
	if want == 0 {
		return
	}
	if sshd.signers == nil {
		s, err := loadHostKeys()
		if err != nil {
			sshd.err = err.Error()
			log.Printf("ssh: host keys: %v", err)
			return
		}
		sshd.signers = s
	}
	WriteShellFiles()
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", want))
	if err != nil {
		sshd.err = err.Error()
		log.Printf("ssh: %v", err)
		return
	}
	sshd.ln, sshd.port = ln, want
	log.Printf("ssh: listening on port %d", want)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go sshServe(conn)
		}
	}()
}

func sshStatus() (bool, string) {
	sshd.mu.Lock()
	defer sshd.mu.Unlock()
	return sshd.ln != nil, sshd.err
}

// ---- Host keys ----

func loadHostKeys() ([]ssh.Signer, error) {
	if err := os.MkdirAll(sys.SSHDir(), 0700); err != nil {
		return nil, err
	}
	var out []ssh.Signer
	for _, kt := range []string{"ed25519", "rsa"} {
		path := filepath.Join(sys.SSHDir(), "ssh_host_"+kt+"_key")
		b, err := os.ReadFile(path)
		if err != nil {
			var key interface{}
			if kt == "ed25519" {
				_, key, err = ed25519.GenerateKey(rand.Reader)
			} else {
				key, err = rsa.GenerateKey(rand.Reader, 3072)
			}
			if err != nil {
				return nil, err
			}
			blk, err := ssh.MarshalPrivateKey(key, "")
			if err != nil {
				return nil, err
			}
			b = pem.EncodeToMemory(blk)
			if err := os.WriteFile(path, b, 0600); err != nil {
				return nil, err
			}
			log.Printf("ssh: generated %s host key", kt)
		}
		s, err := ssh.ParsePrivateKey(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		out = append(out, s)
	}
	return out, nil
}

// ---- authorized_keys ----

type AuthKey struct {
	Line    string `json:"line"`
	Type    string `json:"type"`
	Comment string `json:"comment"`
	Options string `json:"options"`
	FP      string `json:"fp"`
}

func readAuthKeys() []AuthKey {
	b, _ := os.ReadFile(sys.AuthKeysPath())
	var out []AuthKey
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64*1024), 64*1024)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		k, comment, opts, _, err := ssh.ParseAuthorizedKey([]byte(l))
		if err != nil {
			continue
		}
		out = append(out, AuthKey{Line: l, Type: k.Type(), Comment: comment, Options: strings.Join(opts, ","), FP: ssh.FingerprintSHA256(k)})
	}
	return out
}

func writeAuthKeys(keys []AuthKey) error {
	os.MkdirAll(sys.SSHDir(), 0700)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k.Line + "\n")
	}
	return sys.WriteAtomic(sys.AuthKeysPath(), []byte(b.String()), 0600)
}

// ---- Access control ----

func ifaceOfIP(ip net.IP) string {
	ifaces, _ := net.Interfaces()
	for _, in := range ifaces {
		addrs, _ := in.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.Equal(ip) {
				return in.Name
			}
		}
	}
	return ""
}

// sshAllowedIface determines the ingress interface by "which local address the client connected to", equivalent to listening only on that interface
func sshAllowedIface(conn net.Conn, want string) bool {
	if want == "" {
		return true
	}
	la, ok := conn.LocalAddr().(*net.TCPAddr)
	if !ok {
		return false
	}
	if la.IP.IsLoopback() {
		return true
	}
	return firewall.ZoneOf(ifaceOfIP(la.IP)) == want
}

// Simple brute-force protection: 10 failures from the same source within 10 minutes block it for 10 minutes
var sshFails = struct {
	sync.Mutex
	m map[string][]time.Time
}{m: map[string][]time.Time{}}

func sshBanned(host string) bool {
	sshFails.Lock()
	defer sshFails.Unlock()
	cut := time.Now().Add(-10 * time.Minute)
	var keep []time.Time
	for _, t := range sshFails.m[host] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	sshFails.m[host] = keep
	return len(keep) >= 10
}

func sshFailed(host string) {
	sshFails.Lock()
	sshFails.m[host] = append(sshFails.m[host], time.Now())
	sshFails.Unlock()
}

// sshUserOK: OpenWrt has only root; the panel username also works as an alias for root
func sshUserOK(c *config.Config, user string) bool {
	return user == "root" || user == c.Auth.Username
}

func sshServerConfig(c *config.Config, host string) *ssh.ServerConfig {
	sc := &ssh.ServerConfig{
		ServerVersion: "SSH-2.0-AndroidWrt",
		MaxAuthTries:  6,
		PublicKeyCallback: func(m ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if !sshUserOK(c, m.User()) {
				return nil, errors.New("denied")
			}
			kb := key.Marshal()
			for _, k := range readAuthKeys() {
				pk, _, _, _, err := ssh.ParseAuthorizedKey([]byte(k.Line))
				if err == nil && bytes.Equal(pk.Marshal(), kb) {
					return &ssh.Permissions{Extensions: map[string]string{"method": "publickey " + k.FP}}, nil
				}
			}
			return nil, errors.New("denied")
		},
	}
	// Dropbear semantics: PasswordAuth is the master switch; with RootPasswordAuth off, root cannot log in with a password (every login here is root)
	if c.SSH.PasswordAuth && c.SSH.RootPasswordAuth {
		sc.PasswordCallback = func(m ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			cur := config.Get()
			if sshUserOK(cur, m.User()) && cur.Auth.CheckPass(cur.Auth.Username, string(pass)) {
				return &ssh.Permissions{Extensions: map[string]string{"method": "password"}}, nil
			}
			sshFailed(host)
			time.Sleep(time.Second)
			return nil, errors.New("denied")
		}
	}
	for _, s := range sshd.signers {
		sc.AddHostKey(s)
	}
	return sc
}

func sshServe(conn net.Conn) {
	defer conn.Close()
	c := config.Get()
	host, _, _ := net.SplitHostPort(conn.RemoteAddr().String())
	if !sshAllowedIface(conn, c.SSH.Interface) || sshBanned(host) {
		return
	}
	sshd.mu.Lock()
	cfgSSH := sshServerConfig(c, host)
	sshd.mu.Unlock()
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	sc, chans, reqs, err := ssh.NewServerConn(conn, cfgSSH)
	if err != nil {
		return
	}
	conn.SetDeadline(time.Time{})
	log.Printf("ssh: %s logged in as %s (%s)", conn.RemoteAddr(), sc.User(), sc.Permissions.Extensions["method"])
	go sshGlobalRequests(sc, reqs)
	for nc := range chans {
		switch nc.ChannelType() {
		case "session":
			go sshSession(nc)
		case "direct-tcpip":
			go sshDirectTCPIP(nc)
		default:
			nc.Reject(ssh.UnknownChannelType, "unsupported channel type")
		}
	}
	log.Printf("ssh: %s disconnected", conn.RemoteAddr())
}

// ---- Sessions: shell / exec / sftp ----

func sshEnv(term string, extra []string) []string {
	c := config.Get()
	drop := map[string]bool{"PATH": true, "HOME": true, "ENV": true, "TERM": true, "PS1": true, "HOSTNAME": true,
		"USER": true, "LOGNAME": true, "SHELL": true, "TMPDIR": true, "PWD": true, "OLDPWD": true}
	var env []string
	path := "/product/bin:/apex/com.android.runtime/bin:/apex/com.android.art/bin:/system_ext/bin:/system/bin:/system/xbin:/odm/bin:/vendor/bin:/vendor/xbin"
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		if k == "PATH" && v != "" {
			path = v
		}
		if !drop[k] {
			env = append(env, kv)
		}
	}
	env = append(env,
		"PATH="+sys.BinDir+":"+path,
		"HOME="+sys.Base, "USER=root", "LOGNAME=root", "SHELL=/system/bin/sh", "TMPDIR=/data/local/tmp",
		"HOSTNAME="+c.System.Hostname, "ENV="+sys.ProfilePath())
	if term != "" {
		env = append(env, "TERM="+term)
	}
	return append(env, extra...)
}

func exitCode(err error, ps *os.ProcessState) uint32 {
	if ps == nil {
		if err != nil {
			return 255
		}
		return 0
	}
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return uint32(128 + int(ws.Signal()))
	}
	return uint32(ps.ExitCode())
}

func sendExit(ch ssh.Channel, code uint32) {
	ch.SendRequest("exit-status", false, ssh.Marshal(struct{ C uint32 }{code}))
	ch.Close()
}

func sshSession(nc ssh.NewChannel) {
	ch, reqs, err := nc.Accept()
	if err != nil {
		return
	}
	var (
		term       string
		cols, rows uint32
		hasPty     bool
		env        []string
		started    bool
		ptmx       *os.File
		proc       *os.Process
		mu         sync.Mutex
	)
	for req := range reqs {
		ok := false
		switch req.Type {
		case "pty-req":
			var p struct {
				Term          string
				Cols, Rows    uint32
				Width, Height uint32
				Modes         string
			}
			if ssh.Unmarshal(req.Payload, &p) == nil {
				term, cols, rows, hasPty, ok = p.Term, p.Cols, p.Rows, true, true
			}
		case "env":
			var p struct{ Name, Value string }
			if ssh.Unmarshal(req.Payload, &p) == nil && (p.Name == "LANG" || strings.HasPrefix(p.Name, "LC_")) {
				env = append(env, p.Name+"="+p.Value)
				ok = true
			}
		case "window-change":
			var p struct{ Cols, Rows, Width, Height uint32 }
			if ssh.Unmarshal(req.Payload, &p) == nil {
				mu.Lock()
				if ptmx != nil {
					pty.Setsize(ptmx, &pty.Winsize{Cols: uint16(p.Cols), Rows: uint16(p.Rows)})
				}
				cols, rows = p.Cols, p.Rows
				mu.Unlock()
				ok = true
			}
		case "signal":
			var p struct{ Name string }
			if ssh.Unmarshal(req.Payload, &p) == nil {
				mu.Lock()
				if proc != nil {
					if sig, found := sshSignals[p.Name]; found {
						syscall.Kill(-proc.Pid, sig)
					}
				}
				mu.Unlock()
				ok = true
			}
		case "shell", "exec":
			if started {
				break
			}
			args := []string{"-l"}
			if req.Type == "exec" {
				var p struct{ Cmd string }
				if ssh.Unmarshal(req.Payload, &p) != nil {
					break
				}
				args = []string{"-c", p.Cmd}
			}
			cmd := exec.Command("/system/bin/sh", args...)
			cmd.Dir = sys.Base
			if hasPty {
				cmd.Env = sshEnv(term, env)
				f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
				if err != nil {
					log.Printf("ssh: pty: %v", err)
					break
				}
				mu.Lock()
				ptmx, proc = f, cmd.Process
				mu.Unlock()
				started, ok = true, true
				go func() { io.Copy(f, ch) }()
				go func() {
					out := make(chan struct{})
					go func() { io.Copy(ch, f); close(out) }()
					err := cmd.Wait()
					mu.Lock()
					proc = nil
					mu.Unlock()
					// Wait until the output is drained (the read end returns EIO once all child processes exit); if background processes don't exit, wait at most 1 more second
					select {
					case <-out:
					case <-time.After(time.Second):
					}
					f.Close()
					sendExit(ch, exitCode(err, cmd.ProcessState))
				}()
			} else {
				cmd.Env = sshEnv("", env)
				cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
				cmd.Stdout, cmd.Stderr = ch, ch.Stderr()
				cmd.WaitDelay = 2 * time.Second
				stdin, err := cmd.StdinPipe()
				if err != nil {
					break
				}
				if err := cmd.Start(); err != nil {
					log.Printf("ssh: exec: %v", err)
					break
				}
				mu.Lock()
				proc = cmd.Process
				mu.Unlock()
				started, ok = true, true
				go func() { io.Copy(stdin, ch); stdin.Close() }()
				go func() {
					err := cmd.Wait()
					mu.Lock()
					proc = nil
					mu.Unlock()
					sendExit(ch, exitCode(err, cmd.ProcessState))
				}()
			}
		case "subsystem":
			var p struct{ Name string }
			if started || ssh.Unmarshal(req.Payload, &p) != nil || p.Name != "sftp" {
				break
			}
			srv, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(sys.Base))
			if err != nil {
				break
			}
			started, ok = true, true
			go func() {
				// Serve returns nil when the client finishes normally; do not call srv.Close() first, that closes the channel before the client gets the exit status (which made scp report 1)
				code := uint32(0)
				if err := srv.Serve(); err != nil {
					code = 1
				}
				sendExit(ch, code)
			}()
		}
		if req.WantReply {
			req.Reply(ok, nil)
		}
	}
	// Client disconnected: end the process group that is still running
	mu.Lock()
	if proc != nil {
		syscall.Kill(-proc.Pid, syscall.SIGHUP)
	}
	mu.Unlock()
}

var sshSignals = map[string]syscall.Signal{
	"HUP": syscall.SIGHUP, "INT": syscall.SIGINT, "QUIT": syscall.SIGQUIT, "KILL": syscall.SIGKILL,
	"TERM": syscall.SIGTERM, "USR1": syscall.SIGUSR1, "USR2": syscall.SIGUSR2,
}

// ---- Port forwarding ----

func pipe(a, b io.ReadWriteCloser) {
	done := make(chan struct{}, 2)
	go func() { io.Copy(a, b); done <- struct{}{} }()
	go func() { io.Copy(b, a); done <- struct{}{} }()
	<-done
	a.Close()
	b.Close()
}

// ssh -L: local forwarding (allowed by default in Dropbear)
func sshDirectTCPIP(nc ssh.NewChannel) {
	var p struct {
		Host     string
		Port     uint32
		OrigHost string
		OrigPort uint32
	}
	if err := ssh.Unmarshal(nc.ExtraData(), &p); err != nil {
		nc.Reject(ssh.ConnectionFailed, "bad request")
		return
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(p.Host, strconv.Itoa(int(p.Port))), 10*time.Second)
	if err != nil {
		nc.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	ch, reqs, err := nc.Accept()
	if err != nil {
		conn.Close()
		return
	}
	go ssh.DiscardRequests(reqs)
	pipe(ch, conn)
}

// ssh -R: remote forwarding; unless "Gateway Ports" is enabled it listens on loopback only (Dropbear -a semantics)
func sshGlobalRequests(sc *ssh.ServerConn, reqs <-chan *ssh.Request) {
	var mu sync.Mutex
	lns := map[string]net.Listener{}
	defer func() {
		mu.Lock()
		for _, ln := range lns {
			ln.Close()
		}
		mu.Unlock()
	}()
	for req := range reqs {
		switch req.Type {
		case "tcpip-forward":
			var p struct {
				Addr string
				Port uint32
			}
			if ssh.Unmarshal(req.Payload, &p) != nil {
				req.Reply(false, nil)
				continue
			}
			bind := "127.0.0.1"
			if config.Get().SSH.GatewayPorts && p.Addr != "localhost" {
				bind = p.Addr
				if bind == "0.0.0.0" || bind == "*" {
					bind = ""
				}
			}
			ln, err := net.Listen("tcp", net.JoinHostPort(bind, strconv.Itoa(int(p.Port))))
			if err != nil {
				req.Reply(false, nil)
				continue
			}
			port := uint32(ln.Addr().(*net.TCPAddr).Port)
			key := net.JoinHostPort(p.Addr, strconv.Itoa(int(port)))
			mu.Lock()
			lns[key] = ln
			mu.Unlock()
			var reply []byte
			if p.Port == 0 {
				reply = make([]byte, 4)
				binary.BigEndian.PutUint32(reply, port)
			}
			req.Reply(true, reply)
			go func(addr string) {
				for {
					c, err := ln.Accept()
					if err != nil {
						return
					}
					rh, rp, _ := net.SplitHostPort(c.RemoteAddr().String())
					rpn, _ := strconv.Atoi(rp)
					payload := ssh.Marshal(struct {
						Addr     string
						Port     uint32
						OrigAddr string
						OrigPort uint32
					}{addr, port, rh, uint32(rpn)})
					go func() {
						ch, reqs, err := sc.OpenChannel("forwarded-tcpip", payload)
						if err != nil {
							c.Close()
							return
						}
						go ssh.DiscardRequests(reqs)
						pipe(ch, c)
					}()
				}
			}(p.Addr)
		case "cancel-tcpip-forward":
			var p struct {
				Addr string
				Port uint32
			}
			ok := false
			if ssh.Unmarshal(req.Payload, &p) == nil {
				key := net.JoinHostPort(p.Addr, strconv.Itoa(int(p.Port)))
				mu.Lock()
				if ln := lns[key]; ln != nil {
					ln.Close()
					delete(lns, key)
					ok = true
				}
				mu.Unlock()
			}
			req.Reply(ok, nil)
		default:
			if req.WantReply {
				req.Reply(false, nil)
			}
		}
	}
}

// ---- Login shell profile / banner (generated if missing, then left for the user to edit) ----

const profileTemplate = `# AndroidWrt shell profile, loaded by interactive SSH sessions.
# Edit freely; it is not overwritten.
[ -r /system/etc/mkshrc ] && . /system/etc/mkshrc
case $- in *l*)
	[ -f {{BASE}}/etc/banner ] && cat {{BASE}}/etc/banner
	echo " $(cat {{BASE}}/run/version 2>/dev/null), Android $(getprop ro.build.version.release) ($(getprop ro.product.model))"
	echo " Configuration: {{BASE}}/etc/config.json (applied automatically when saved)"
	echo " -----------------------------------------------------"
	;;
esac
PS1='root@${HOSTNAME}:${PWD} # '
alias ll='ls -alF'
`

var defaultBanner = strings.Join([]string{
	"    _              _           _     ___        __    _   \n",
	"   / \\   _ __   __| |_ __ ___ (_) __| \\ \\      / / __| |_ \n",
	"  / _ \\ | '_ \\ / _` | '__/ _ \\| |/ _` |\\ \\ /\\ / / '__| __|\n",
	" / ___ \\| | | | (_| | | | (_) | | (_| | \\ V  V /| |  | |_ \n",
	"/_/   \\_\\_| |_|\\__,_|_|  \\___/|_|\\__,_|  \\_/\\_/ |_|   \\__|\n",
	" -----------------------------------------------------\n",
	" AndroidWrt - https://androidwrt.org\n",
	" (C) AndroidWrt Foundation & Hikaru (i@rua.moe)\n",
	" -----------------------------------------------------\n",
}, "")

// SSHReload drops loaded host keys (e.g. after a backup restore) and restarts the listener.
func SSHReload(c *config.Config) {
	sshd.mu.Lock()
	sshd.signers = nil
	if sshd.ln != nil {
		sshd.ln.Close()
		sshd.ln, sshd.port = nil, 0
	}
	sshd.mu.Unlock()
	SSHApply(c)
}

func WriteShellFiles() {
	os.WriteFile(filepath.Join(sys.RunDir, "version"), []byte(sys.FirmwareVersion+"\n"), 0644)
	profile := strings.ReplaceAll(profileTemplate, "{{BASE}}", sys.Base)
	for path, body := range map[string]string{sys.ProfilePath(): profile, sys.BannerPath(): defaultBanner} {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			os.WriteFile(path, []byte(body), 0644)
		}
	}
}

// ---- HTTP ----

// HSSH System → Administration → SSH Access
func HSSH(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var in config.SSHConfig
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Port < 1 || in.Port > 65535 ||
			(in.Interface != "" && in.Interface != "lan" && in.Interface != "wan") {
			httpx.FailCode(w, 400, "bad_request", "ssh")
			return
		}
		c := config.Get()
		c.SSH = in
		if err := config.Save(c); err != nil {
			httpx.FailCode(w, 500, "save_failed", err.Error())
			return
		}
		SSHApply(c)
		if _, e := sshStatus(); e != "" {
			httpx.FailCode(w, 500, "ssh_failed", e)
			return
		}
		httpx.Result(w, "saved_applied", nil)
		return
	}
	running, e := sshStatus()
	lan, wan := firewall.ZoneDevices()
	nets := map[string][]string{"lan": lan, "wan": wan}
	var keys []map[string]string
	sshd.mu.Lock()
	for _, s := range sshd.signers {
		keys = append(keys, map[string]string{"type": s.PublicKey().Type(), "fp": ssh.FingerprintSHA256(s.PublicKey())})
	}
	sshd.mu.Unlock()
	httpx.OK(w, map[string]interface{}{"config": config.Get().SSH, "running": running, "error": e, "networks": nets, "hostKeys": keys, "etcDir": sys.EtcDir})
}

// HSSHKeys System → Administration → SSH-Keys (etc/ssh/authorized_keys)
func HSSHKeys(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var in struct {
			Action string `json:"action"` // add | delete
			Key    string `json:"key"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		keys := readAuthKeys()
		switch in.Action {
		case "add":
			line := strings.TrimSpace(in.Key)
			k, comment, opts, rest, err := ssh.ParseAuthorizedKey([]byte(line))
			if err != nil || strings.TrimSpace(string(rest)) != "" {
				httpx.FailCode(w, 400, "ssh_key_invalid", "")
				return
			}
			for _, x := range keys {
				if x.FP == ssh.FingerprintSHA256(k) {
					httpx.FailCode(w, 400, "ssh_key_exists", "")
					return
				}
			}
			keys = append(keys, AuthKey{Line: line, Type: k.Type(), Comment: comment, Options: strings.Join(opts, ","), FP: ssh.FingerprintSHA256(k)})
		case "delete":
			var kept []AuthKey
			for _, x := range keys {
				if x.Line != in.Key {
					kept = append(kept, x)
				}
			}
			keys = kept
		default:
			httpx.FailCode(w, 400, "bad_request", in.Action)
			return
		}
		if err := writeAuthKeys(keys); err != nil {
			httpx.FailCode(w, 500, "save_failed", err.Error())
			return
		}
	}
	keys := readAuthKeys()
	if keys == nil {
		keys = []AuthKey{}
	}
	httpx.OK(w, keys)
}
