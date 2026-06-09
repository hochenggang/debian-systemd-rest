package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// runCommand 同步执行命令并返回合并输出。
// 带 15s 超时，避免 systemctl 子进程卡死时把 handler goroutine 耗光。
func runCommand(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return string(out), fmt.Errorf("%s %v: timeout after 15s", name, args)
	}
	return string(out), err
}

// ---------- systemd 封装 ----------

// getServiceStatus 查询服务状态：started / stopped / crashed / unknown
func getServiceStatus(name string) string {
	out, err := runCommand("systemctl", "is-active", unitName(name))
	status := strings.TrimSpace(out)
	if err == nil && status == "active" {
		return "started"
	}
	switch status {
	case "inactive":
		return "stopped"
	case "failed":
		return "crashed"
	default:
		log.Printf("getServiceStatus %s: %v: %q", name, err, status)
		return "unknown"
	}
}

// isEnabledInDefault 查询是否开机自启（WantedBy=multi-user.target）
func isEnabledInDefault(name string) bool {
	out, err := runCommand("systemctl", "is-enabled", unitName(name))
	status := strings.TrimSpace(out)
	return err == nil && status == "enabled"
}

func enableService(name string) error {
	_, err := runCommand("systemctl", "enable", unitName(name))
	return err
}

func startService(name string) error {
	_, err := runCommand("systemctl", "start", unitName(name))
	return err
}

func stopService(name string) error {
	_, err := runCommand("systemctl", "stop", unitName(name))
	return err
}

func restartService(name string) error {
	_, err := runCommand("systemctl", "restart", unitName(name))
	return err
}

func disableService(name string) error {
	_, err := runCommand("systemctl", "disable", unitName(name))
	return err
}

// daemonReload 执行 systemctl daemon-reload（写入/删除 unit 文件后调用）
func daemonReload() error {
	_, err := runCommand("systemctl", "daemon-reload")
	return err
}

// ---------- 文件系统 ----------

// unitName 返回带 app- 前缀的 systemd unit 名称
func unitName(name string) string {
	return "app-" + name
}

// projectUser 返回带 app- 前缀的系统用户/组名
func projectUser(name string) string {
	return "app-" + name
}

// unitFilePath 返回 systemd unit 文件路径
func unitFilePath(name string) string {
	return filepath.Join("/etc/systemd/system", unitName(name)+".service")
}

// serviceExists 通过 /etc/systemd/system/<name>.service 是否存在判断
func serviceExists(name string) bool {
	_, err := os.Stat(unitFilePath(name))
	return err == nil
}

// writeServiceScript 写入 systemd unit 文件（0644）并 daemon-reload
func writeServiceScript(name, content string) error {
	path := unitFilePath(name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return err
	}
	return daemonReload()
}

// deleteServiceScript 删除 systemd unit 文件并 daemon-reload
func deleteServiceScript(name string) error {
	path := unitFilePath(name)
	if err := os.Remove(path); err != nil {
		return err
	}
	return daemonReload()
}

// projectDir /opt/<name>
func projectDir(name string) string {
	return "/opt/" + name
}

// projectBinPath /opt/<name>/bin
func projectBinPath(name string) string {
	return projectDir(name) + "/bin"
}

// projectEnvPath /opt/<name>/env
func projectEnvPath(name string) string {
	return projectDir(name) + "/env"
}

func removeDir(p string) error {
	return os.RemoveAll(p)
}

// ---------- 用户与权限 ----------

// ensureProjectUser 幂等创建带 app- 前缀的 nologin 系统用户与组。
//   Debian: groupadd --system / useradd --system --no-create-home
func ensureProjectUser(name string) error {
	user := projectUser(name)
	if _, err := runCommand("getent", "group", user); err != nil {
		if out, err := runCommand("groupadd", "--system", user); err != nil {
			return fmt.Errorf("groupadd %s: %s: %w", user, strings.TrimSpace(out), err)
		}
	}
	if _, err := runCommand("getent", "passwd", user); err != nil {
		out, err := runCommand("useradd", "--system", "--no-create-home",
			"--shell", "/usr/sbin/nologin", "--gid", user, "--comment", user, user)
		if err != nil {
			return fmt.Errorf("useradd %s: %s: %w", user, strings.TrimSpace(out), err)
		}
	}
	return nil
}

// chownProjectDir 递归 chown + chmod：目录 0750 / 文件 0640 / 可执行 0750，其他人无权限
func chownProjectDir(path, name string) error {
	user := projectUser(name)
	if out, err := runCommand("chown", "-R", user+":"+user, path); err != nil {
		return fmt.Errorf("chown %s: %s: %w", path, strings.TrimSpace(out), err)
	}
	if out, err := runCommand("chmod", "-R", "u+rwX,g+rX,o-rwx", path); err != nil {
		return fmt.Errorf("chmod %s: %s: %w", path, strings.TrimSpace(out), err)
	}
	return nil
}

// ---------- env 文件 ----------

// writeEnvFile 把 env map 写入 /opt/<name>/env。
// value 用 shell 单引号包裹并把内部的 ' 转义为 '\''，
// 这样 systemd EnvironmentFile 加载时不会展开 $ / ` 等字符。
func writeEnvFile(path string, env map[string]string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	for k, v := range env {
		if !validEnvKey(k) {
			return fmt.Errorf("invalid env key: %q", k)
		}
		safe := "'" + strings.ReplaceAll(v, "'", `'\''`) + "'"
		if _, err := fmt.Fprintf(w, "%s=%s\n", k, safe); err != nil {
			return err
		}
	}
	return w.Flush()
}

var envKeyRegex = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func validEnvKey(k string) bool {
	return envKeyRegex.MatchString(k)
}
