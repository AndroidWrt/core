package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func registerAPI(mux *http.ServeMux) {
	mux.HandleFunc("/api/login", hLogin)
	mux.HandleFunc("/api/logout", hLogout)
	mux.HandleFunc("/api/auth/check", hAuthCheck)
	mux.HandleFunc("/api/password", hPassword)
	mux.HandleFunc("/api/ui", hUI)
	mux.HandleFunc("/api/system", hSystem)
	mux.HandleFunc("/api/status", hStatus)
	mux.HandleFunc("/api/sysinfo", hSysinfo)
	mux.HandleFunc("/api/realtime", hRealtime)
	mux.HandleFunc("/api/realtime/conntrack", hConntrack)
	mux.HandleFunc("/api/config", hConfig)
	mux.HandleFunc("/api/toggle", hToggle)
	mux.HandleFunc("/api/apply", hApply)
	mux.HandleFunc("/api/nodes", hNodes)
	mux.HandleFunc("/api/nodes/active", hNodeActive)
	mux.HandleFunc("/api/nodes/import", hNodesImport)
	mux.HandleFunc("/api/nodes/delete", hNodeDelete)
	mux.HandleFunc("/api/logs", hLogs)
	mux.HandleFunc("/api/netctl", hNetctl)
	mux.HandleFunc("/api/netctl/apply", hNetctlApply)
	mux.HandleFunc("/api/interfaces", hInterfaces)
	mux.HandleFunc("/api/routes", hRoutes)
	mux.HandleFunc("/api/hotspot", hHotspot)
	mux.HandleFunc("/api/update", hUpdate)
	mux.HandleFunc("/api/update/check", hUpdateCheck)
	mux.HandleFunc("/api/nodes/ping", hNodesPing)
	mux.HandleFunc("/api/subs/update", hSubsUpdate)
	mux.HandleFunc("/api/subs/delete-nodes", hSubsDeleteNodes)
	mux.HandleFunc("/api/rules/update", hRulesUpdate)
	mux.HandleFunc("/api/rules/info", hRulesInfo)
	mux.HandleFunc("/api/ssh", hSSH)
	mux.HandleFunc("/api/firewall", hFirewall)
	mux.HandleFunc("/api/ssh/keys", hSSHKeys)
	mux.HandleFunc("/api/backup", hBackup)
	mux.HandleFunc("/api/backup/check", hRestoreCheck)
	mux.HandleFunc("/api/backup/restore", hRestoreApply)
	mux.HandleFunc("/api/backup/reset", hReset)
}

func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func ok(w http.ResponseWriter, v interface{}) { writeJSON(w, 200, v) }

// hUI public endpoint: the UI language is needed before login (corresponds to LuCI's luci.main.lang)
func hUI(w http.ResponseWriter, r *http.Request) {
	c := getConfig()
	ok(w, map[string]string{"lang": c.System.Lang, "hostname": c.System.Hostname})
}

// hSystem reads/saves the System → System settings (hostname, language)
func hSystem(w http.ResponseWriter, r *http.Request) {
	c := getConfig()
	if r.Method == http.MethodGet {
		ok(w, c.System)
		return
	}
	var in SystemConfig
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		failCode(w, 400, "bad_request", err.Error())
		return
	}
	if strings.TrimSpace(in.Hostname) == "" {
		in.Hostname = c.System.Hostname
	}
	if in.Lang == "" {
		in.Lang = "auto"
	}
	c.System = in
	if err := saveConfig(c); err != nil {
		failCode(w, 500, "save_failed", err.Error())
		return
	}
	ok(w, c.System)
}

func hStatus(w http.ResponseWriter, r *http.Request) {
	ok(w, getStatus())
}

func hConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		c := *getConfig()
		c.Auth = AuthConfig{Username: c.Auth.Username} // do not send the password hash
		ok(w, &c)
		return
	}
	if r.Method != http.MethodPost {
		failCode(w, 405, "bad_request", "method")
		return
	}
	var in Config
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		failCode(w, 400, "bad_request", err.Error())
		return
	}
	in.Auth = getConfig().Auth // keep auth; it must not be overwritten via config
	if !interModes[in.Intercept] {
		in.Intercept = "auto"
	}
	if err := validateFirewall(&in.Firewall); err != nil {
		failErr(w, 400, "bad_request", err)
		return
	}
	if err := saveConfig(&in); err != nil {
		failCode(w, 500, "save_failed", err.Error())
		return
	}
	sshApply(&in)
	if err := fwApply(&in, false); err != nil {
		failErr(w, 500, "apply_failed", err)
		return
	}
	if err := reconcile(&in); err != nil {
		failErr(w, 500, "apply_failed", err)
		return
	}
	result(w, "saved_applied", nil)
}

func hToggle(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	c := getConfig()
	c.Enabled = in.Enabled
	saveConfig(c)
	if err := reconcile(c); err != nil {
		failErr(w, 500, "apply_failed", err)
		return
	}
	ok(w, map[string]bool{"enabled": c.Enabled})
}

func hApply(w http.ResponseWriter, r *http.Request) {
	c := getConfig()
	if err := reconcile(c); err != nil {
		failErr(w, 500, "apply_failed", err)
		return
	}
	result(w, "applied", nil)
}

func hNodes(w http.ResponseWriter, r *http.Request) {
	c := getConfig()
	if r.Method == http.MethodGet {
		ok(w, c.Nodes)
		return
	}
	if r.Method != http.MethodPost {
		failCode(w, 405, "bad_request", "method")
		return
	}
	var n Node
	if err := json.NewDecoder(r.Body).Decode(&n); err != nil {
		failCode(w, 400, "bad_request", err.Error())
		return
	}
	if n.ID == "" {
		n.ID = fmt.Sprintf("n%d", time.Now().UnixNano())
		c.Nodes = append(c.Nodes, n)
	} else {
		found := false
		for i := range c.Nodes {
			if c.Nodes[i].ID == n.ID {
				c.Nodes[i] = n
				found = true
				break
			}
		}
		if !found {
			c.Nodes = append(c.Nodes, n)
		}
	}
	saveConfig(c)
	// The node being edited is in use: regenerate the config, otherwise the running xray keeps the old parameters
	if c.Enabled && nodeInUse(c, n.ID) {
		if err := reconcile(c); err != nil {
			failErr(w, 500, "apply_failed", err)
			return
		}
	}
	ok(w, n)
}

func hNodeActive(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	c := getConfig()
	c.Proxy.TCPNode = in.ID
	saveConfig(c)
	if c.Enabled {
		if err := reconcile(c); err != nil {
			failErr(w, 500, "apply_failed", err)
			return
		}
	}
	ok(w, map[string]string{"active": in.ID})
}

func hNodeDelete(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	c := getConfig()
	inUse := nodeInUse(c, in.ID)
	var out []Node
	for _, n := range c.Nodes {
		if n.ID != in.ID {
			out = append(out, n)
		}
	}
	c.Nodes = out
	dropDangling(c)
	saveConfig(c)
	if c.Enabled && inUse {
		if err := reconcile(c); err != nil {
			failErr(w, 500, "apply_failed", err)
			return
		}
	}
	ok(w, map[string]int{"count": len(out)})
}

func hNodesImport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"` // multi-line share links or subscription content
		URL  string `json:"url"`  // subscription URL
	}
	json.NewDecoder(r.Body).Decode(&in)
	text := in.Text
	if in.URL != "" {
		body, err := fetchSubscription(in.URL)
		if err != nil {
			failCode(w, 400, "sub_fetch_failed", err.Error())
			return
		}
		text = body
	}
	nodes, errs := parseLinks(text)
	if len(nodes) == 0 {
		failCode(w, 400, "no_nodes_parsed", strings.Join(errs, "; "))
		return
	}
	c := getConfig()
	c.Nodes = append(c.Nodes, nodes...)
	if c.Proxy.TCPNode == "" && len(c.Nodes) > 0 {
		c.Proxy.TCPNode = c.Nodes[0].ID
	}
	saveConfig(c)
	ok(w, map[string]interface{}{"imported": len(nodes), "errors": errs})
}

func hLogs(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	allow := map[string]string{
		"xray":        "xray.log",
		"xray-access": "xray-access.log",
		"smartdns":    "smartdns.log",
		"reborn":      "reborn.log",
	}
	fn, known := allow[name]
	if !known {
		failCode(w, 400, "unknown_log", name)
		return
	}
	b, _ := tailFile(filepath.Join(LogDir, fn), 400)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write(b)
}

func tailFile(path string, lines int) ([]byte, error) {
	out, err := exec.Command("/system/bin/tail", "-n", fmt.Sprintf("%d", lines), path).CombinedOutput()
	if err != nil {
		return os.ReadFile(path)
	}
	return out, nil
}
