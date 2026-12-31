// unityperf-cli is a console application so PowerShell and agents can use
// stdout, exit codes and pipes even when the GUI isn't running.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	ctl "unityperf/internal/capturectl"
	"unityperf/services"
)

const usage = `unityperf-cli  ·  UnityPerf automation v1

  unityperf-cli schema
  unityperf-cli help <command>
  unityperf-cli instances
  unityperf-cli --pid <PID> status
  unityperf-cli --pid auto --read-only stats
  unityperf-cli --pid <PID> view --page tracks --index 150 --tab timeline
  unityperf-cli --example slowest --limit 5
  unityperf-cli --file <capture.upac> stats
  unityperf-cli --rdc <frame.rdc> rdc-event
  unityperf-cli web-view --path <capture.upac 或目录> [--force]
  unityperf-cli [--pid <PID> | --example | --file PATH | --rdc PATH] stdio
  unityperf-cli [--pid <PID>] mcp

web-view 为网页版生成解析文件（录制名加 .view），打开时不必再下载和解析整份录制。
目录会连同子目录一起处理，已是最新的会跳过。

单次调用输出一个 JSON。stdio 按行读取 JSON 并逐行回复，保持同一会话，EOF 后释放。
未指定 --pid 时只操作独立会话。单次调用可直接读取设备或离线数据。
使用 --timeout 秒数设置桌面请求时限，默认 330 秒。--pretty 仅用于单次命令。
--pid auto 要求恰好一个可控桌面实例。--read-only 只允许只读命令。
`

type options struct {
	pid             int
	file, rdc       string
	example, pretty bool
	auto, readOnly  bool
	timeout         time.Duration
}

func parse(argv []string) (options, ctl.Request, error) {
	o := options{timeout: 330 * time.Second}
	r := ctl.Request{Args: ctl.Args{}}
	seen := map[string]bool{}
	for i := 0; i < len(argv); i++ {
		token := argv[i]
		if token == "-h" || token == "--help" {
			if r.Command != "" {
				r.Args["name"] = r.Command
			}
			r.Command = "help"
			continue
		}
		if !strings.HasPrefix(token, "--") {
			if r.Command == "" {
				r.Command = token
				continue
			}
			if r.Command == "help" && r.Args["name"] == nil {
				r.Args["name"] = token
				continue
			}
			return o, r, fmt.Errorf("意外的参数 %q，请使用 --参数名 值", token)
		}
		key, value, explicit := strings.Cut(token[2:], "=")
		if seen[key] {
			return o, r, fmt.Errorf("重复参数 --%s", key)
		}
		seen[key] = true
		if !explicit {
			if i+1 < len(argv) && !strings.HasPrefix(argv[i+1], "--") && key != "example" && key != "pretty" && key != "read-only" && key != "force" {
				i++
				value = argv[i]
			} else {
				if key != "example" && key != "pretty" && key != "read-only" && key != "force" {
					c, _ := ctl.Find(r.Command)
					if c.Args[key].Type != "bool" {
						return o, r, fmt.Errorf("--%s 缺少值", key)
					}
				}
				value = "true"
			}
		}
		switch key {
		case "pid", "timeout":
			if key == "pid" && value == "auto" {
				o.auto = true
				continue
			}
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 || (key == "timeout" && n > 900) {
				return o, r, fmt.Errorf("无效的 --%s", key)
			}
			if key == "pid" {
				o.pid = n
			} else {
				o.timeout = time.Duration(n) * time.Second
			}
		case "file", "rdc":
			if value == "" {
				return o, r, fmt.Errorf("--%s 缺少路径", key)
			}
			if key == "file" {
				o.file = value
			} else {
				o.rdc = value
			}
		case "example", "pretty", "read-only":
			if value != "true" {
				return o, r, fmt.Errorf("使用 --%s 即可", key)
			}
			if key == "read-only" {
				o.readOnly = true
			} else if key == "example" {
				o.example = true
			} else {
				o.pretty = true
			}
		default:
			r.Args[key] = value
		}
	}
	n := 0
	for _, has := range []bool{o.example, o.file != "", o.rdc != "", o.pid != 0 || o.auto} {
		if has {
			n++
		}
	}
	if n > 1 {
		return o, r, errors.New("--pid、--file、--rdc 和 --example 只能选择一个")
	}
	if r.Command == "" {
		if len(argv) == 0 {
			r.Command = "help"
		} else {
			return o, r, errors.New("缺少命令，请使用 schema")
		}
	}
	return o, r, nil
}

// webView needs no session, so a web server can run it for each upload.
func webView(o options, r ctl.Request) ctl.Result {
	path, _ := r.Args["path"].(string)
	force, forced := r.Args["force"]
	known := 1
	if forced {
		known++
	}
	if path == "" || len(r.Args) != known || (forced && force != "true") {
		return ctl.Failure(r, "invalid_arguments", errors.New("用法：web-view --path <capture.upac 或目录> [--force]"))
	}
	if o.pid != 0 || o.auto || o.example || o.file != "" || o.rdc != "" {
		return ctl.Failure(r, "invalid_arguments", errors.New("web-view 不接受会话参数"))
	}
	if o.readOnly {
		return ctl.Failure(r, "read_only", errors.New("只读会话不允许此操作"))
	}
	views, err := services.BuildWebViews(path, forced)
	if err != nil {
		result := ctl.Failure(r, "operation_failed", err)
		if len(views) > 1 {
			result.Data = views
		}
		return result
	}
	return ctl.Success(r, views)
}

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout)) }

func run(argv []string, in io.Reader, out io.Writer) int {
	o, r, err := parse(argv)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	if o.pretty && r.Command != "stdio" {
		enc.SetIndent("", "  ")
	}
	send := func(reply ctl.Result) int {
		if err := enc.Encode(reply); err != nil {
			return 1
		}
		if reply.OK {
			return 0
		}
		if reply.Error != nil {
			switch reply.Error.Code {
			case "invalid_arguments", "unknown_command", "invalid_json", "confirmation_required", "read_only":
				return 2
			case "transport", "timeout", "unavailable", "protocol":
				return 3
			}
		}
		return 1
	}
	invalid := func(err error) int { return send(ctl.Failure(r, "invalid_arguments", err)) }
	if err != nil {
		return invalid(err)
	}
	if r.Command == "help" {
		if name, ok := r.Args["name"].(string); ok {
			if c, ok := ctl.Find(name); ok {
				return send(ctl.Success(r, c))
			}
			return invalid(fmt.Errorf("未知命令 %q", name))
		}
		fmt.Fprint(out, usage)
		for _, c := range ctl.Catalog {
			fmt.Fprintf(out, "  %-19s %s\n", c.Name, c.Description)
		}
		return 0
	}
	if r.Command == "instances" {
		if len(r.Args) > 0 {
			return invalid(errors.New("instances 不接受参数"))
		}
		rows, err := ctl.Instances()
		if err != nil {
			return send(ctl.Failure(r, "transport", err))
		}
		return send(ctl.Success(r, rows))
	}
	if r.Command == "web-view" {
		return send(webView(o, r))
	}
	stream := r.Command == "stdio" || r.Command == "mcp"
	if stream && (len(r.Args) > 0 || o.pretty) {
		return invalid(errors.New("stdio 和 mcp 仅接受会话参数，使用紧凑 JSON"))
	}
	if o.auto {
		instances, err := ctl.Instances()
		if err != nil {
			return send(ctl.Failure(r, "transport", err))
		}
		if len(instances) != 1 {
			return send(ctl.Failure(r, "unavailable", fmt.Errorf("发现 %d 个可控桌面实例，请先运行 instances 并指定唯一 PID", len(instances))))
		}
		o.pid = instances[0]["pid"].(int)
	}
	var engine *ctl.Engine
	if o.pid == 0 {
		service := services.NewPerfService()
		defer service.ServiceShutdown()
		engine = ctl.NewEngine(service, nil)
		defer engine.Close()
		var init ctl.Request
		switch {
		case o.example:
			init.Command = "example"
		case o.file != "":
			init = ctl.Request{Command: "open", Args: ctl.Args{"path": o.file}}
		case o.rdc != "":
			init = ctl.Request{Command: "rdc-open", Args: ctl.Args{"path": o.rdc}}
		}
		if init.Command != "" {
			result := engine.Execute(init)
			if !result.OK {
				return send(result)
			}
		}
	}
	dispatch := func(req ctl.Request) ctl.Result {
		if c, ok := ctl.Find(req.Command); ok && o.readOnly && c.Effect != "read" {
			return ctl.Failure(req, "read_only", errors.New("只读会话不允许此操作"))
		}
		if req.Command == "schema" && o.readOnly {
			return ctl.Success(req, ctl.Args{"version": 1, "indexBase": 0, "commands": ctl.ReadOnlyCatalog()})
		}
		if o.pid == 0 {
			if !stream {
				switch req.Command {
				case "connect", "connect-ios", "connect-ip", "disconnect", "listen", "pause", "resume", "clear", "live", "deep-profile", "call-stacks", "wait",
					"screen-start", "screen-stop", "energy-start", "energy-stop", "gpu-counters-start", "gpu-counters-stop", "gpu-attach", "gpu-restart", "gpu-stop", "gpu-capture", "rdc-close", "view":
					return ctl.Failure(req, "invalid_arguments", errors.New("此操作需要 --pid 桌面会话或 stdio 持久会话"))
				}
			}
			return engine.Execute(req)
		}
		// Paths are relative to the agent, not to the GUI's working directory.
		if c, ok := ctl.Find(req.Command); ok {
			a, err := ctl.Normalize(c, req.Args)
			if err != nil {
				return ctl.Failure(req, "invalid_arguments", err)
			}
			req.Args = a
		}
		return ctl.Call(o.pid, req, o.timeout)
	}
	if r.Command == "mcp" {
		return serveMCP(in, enc, dispatch, o.pid != 0, o.readOnly)
	}
	if !stream {
		return send(dispatch(r))
	}
	scan := bufio.NewScanner(in)
	scan.Buffer(make([]byte, 4096), ctl.MaxRequest)
	for scan.Scan() {
		line := bytes.TrimSpace(scan.Bytes())
		if len(line) == 0 {
			continue
		}
		req, bad := ctl.Decode(line)
		if bad != nil {
			if enc.Encode(bad) != nil {
				return 1
			}
			continue
		}
		if enc.Encode(dispatch(req)) != nil {
			return 1
		}
	}
	if err = scan.Err(); err != nil {
		return send(ctl.Failure(r, "invalid_json", err))
	}
	return 0
}
