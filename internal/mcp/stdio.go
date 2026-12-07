package mcp

import (
	"bufio"
	"bytes"
	"io"
	"net/http"
	"time"
)

// RunStdioRelay bridges a stdio MCP client to OpenPaw's per-run HTTP MCP
// endpoint: each JSON-RPC line on in is POSTed to url, and any response body is
// written to out as one line. Antigravity's ACP server only accepts stdio MCP
// servers, so this is how agy agents reach OpenPaw's tools.
func RunStdioRelay(url string, in io.Reader, out io.Writer) error {
	client := &http.Client{Timeout: 10 * time.Minute}
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64<<10), 10<<20)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		resp, err := client.Post(url, "application/json", bytes.NewReader(line))
		if err != nil {
			return err
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return err
		}
		if body = bytes.TrimSpace(body); len(body) > 0 && resp.StatusCode != http.StatusAccepted {
			out.Write(append(body, '\n'))
		}
	}
	return scanner.Err()
}
