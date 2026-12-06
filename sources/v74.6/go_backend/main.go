package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"nexus.local/backend/internal/aula"
	"nexus.local/backend/internal/update"
	"nexus.local/backend/internal/usage"
)

const protocol = 1
const maxRequest = 1 << 20

type request struct {
	Protocol int             `json:"protocol"`
	Method   string          `json:"method"`
	Params   json.RawMessage `json:"params"`
}

type response struct {
	Protocol int    `json:"protocol"`
	OK       bool   `json:"ok"`
	Result   any    `json:"result"`
	Error    string `json:"error,omitempty"`
	Code     string `json:"code,omitempty"`
}

func invoke(req request) (any, error) {
	switch req.Method {
	case "ping":
		return "Nexus Go backend", nil
	case "aula.read":
		var params struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.Path == "" {
			return nil, errors.New("键盘接口路径不正确")
		}
		return aula.Read(params.Path)
	case "update.check":
		var params struct {
			Repository string `json:"repository"`
			Installed  string `json:"installed"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return nil, errors.New("更新请求格式不正确")
		}
		return update.Check(context.Background(), params.Repository, params.Installed)
	case "update.verify":
		var params struct {
			Path     string `json:"path"`
			Size     int64  `json:"size"`
			Checksum string `json:"checksum"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.Path == "" {
			return nil, errors.New("安装包校验请求格式不正确")
		}
		return nil, update.Verify(params.Path, params.Size, params.Checksum)
	case "usage.calculate":
		var params usage.Request
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return nil, errors.New("续航估算请求格式不正确")
		}
		return usage.Calculate(params)
	default:
		return nil, errors.New("后端不支持此操作")
	}
}

func handle(line []byte) response {
	reply := response{Protocol: protocol}
	var req request
	if err := json.Unmarshal(line, &req); err != nil || req.Protocol != protocol {
		reply.Code = "protocol"
		reply.Error = "后端请求格式或版本不正确"
		return reply
	}
	result, err := invoke(req)
	if err != nil {
		reply.Error = err.Error()
		if errors.Is(err, aula.ErrNoReport) {
			reply.Code = "no_report"
		} else if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
			reply.Code = "file"
		}
		return reply
	}
	reply.OK = true
	reply.Result = result
	return reply
}

func serve(input io.Reader, output io.Writer, stream bool) error {
	lines := bufio.NewScanner(input)
	lines.Buffer(make([]byte, 4096), maxRequest+1)
	writer := json.NewEncoder(output)
	for lines.Scan() {
		if err := writer.Encode(handle(lines.Bytes())); err != nil {
			return err
		}
		if !stream {
			return nil
		}
	}
	return lines.Err()
}

func main() {
	stream := len(os.Args) == 2 && os.Args[1] == "--stream"
	if err := serve(os.Stdin, os.Stdout, stream); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
