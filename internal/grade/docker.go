package grade

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	dockerAPI         = "/v1.43"
	JobLabel          = "agentmark.job"
	OriginLabel       = "agentmark.origin"
	ServerOrigin      = "server"
	stdoutStream      = 1
	stderrStream      = 2
	frameHeaderLength = 8
)

var ErrDockerUnavailable = errors.New("docker unavailable")

type Docker struct {
	Origin string
	socket string
	client *http.Client
}

func NewDocker(host string) (*Docker, error) {
	socket, ok := strings.CutPrefix(host, "unix://")
	if !ok {
		return nil, fmt.Errorf("%w: unsupported DOCKER_HOST %q", ErrDockerUnavailable, host)
	}
	d := &Docker{socket: socket}
	d.client = &http.Client{Transport: &http.Transport{DialContext: d.dial}}
	return d, nil
}

func (d *Docker) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", d.socket)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDockerUnavailable, err)
	}
	return conn, nil
}

type apiError struct {
	Status  int
	Message string
}

func (e *apiError) Error() string { return fmt.Sprintf("docker api %d: %s", e.Status, e.Message) }

func isNotFound(err error) bool {
	var api *apiError
	return errors.As(err, &api) && api.Status == http.StatusNotFound
}

func (d *Docker) do(ctx context.Context, method, path string, body io.Reader, contentType string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://docker"+dockerAPI+path, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		var message struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &message) != nil || message.Message == "" {
			message.Message = strings.TrimSpace(string(raw))
		}
		return nil, &apiError{Status: resp.StatusCode, Message: message.Message}
	}
	return resp, nil
}

func (d *Docker) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	contentType := ""
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body, contentType = bytes.NewReader(raw), "application/json"
	}
	resp, err := d.do(ctx, method, path, body, contentType)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		_, err = io.Copy(io.Discard, resp.Body)
		return err
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (d *Docker) Ping(ctx context.Context) error {
	return d.call(ctx, http.MethodGet, "/_ping", nil, nil)
}

type HostConfig struct {
	NetworkMode    string            `json:"NetworkMode"`
	ReadonlyRootfs bool              `json:"ReadonlyRootfs"`
	Tmpfs          map[string]string `json:"Tmpfs"`
	Memory         int64             `json:"Memory"`
	MemorySwap     int64             `json:"MemorySwap"`
	NanoCPUs       int64             `json:"NanoCpus"`
	PidsLimit      int64             `json:"PidsLimit"`
	CapDrop        []string          `json:"CapDrop"`
	SecurityOpt    []string          `json:"SecurityOpt"`
	AutoRemove     bool              `json:"AutoRemove"`
	LogConfig      LogConfig         `json:"LogConfig"`
}

type LogConfig struct {
	Type   string            `json:"Type"`
	Config map[string]string `json:"Config"`
}

type ContainerConfig struct {
	Image           string            `json:"Image"`
	Cmd             []string          `json:"Cmd"`
	Env             []string          `json:"Env"`
	User            string            `json:"User"`
	WorkingDir      string            `json:"WorkingDir"`
	Labels          map[string]string `json:"Labels"`
	AttachStdin     bool              `json:"AttachStdin"`
	AttachStdout    bool              `json:"AttachStdout"`
	AttachStderr    bool              `json:"AttachStderr"`
	OpenStdin       bool              `json:"OpenStdin"`
	StdinOnce       bool              `json:"StdinOnce"`
	NetworkDisabled bool              `json:"NetworkDisabled"`
	HostConfig      HostConfig        `json:"HostConfig"`
}

func (d *Docker) create(ctx context.Context, config ContainerConfig) (string, error) {
	var created struct {
		ID string `json:"Id"`
	}
	config.Labels = d.originLabelled(config.Labels)
	if err := d.call(ctx, http.MethodPost, "/containers/create", config, &created); err != nil {
		return "", err
	}
	return created.ID, nil
}

func (d *Docker) originLabelled(labels map[string]string) map[string]string {
	if d.Origin == "" {
		return labels
	}
	tagged := maps.Clone(labels)
	if tagged == nil {
		tagged = map[string]string{}
	}
	tagged[OriginLabel] = d.Origin
	return tagged
}

func (d *Docker) start(ctx context.Context, id string) error {
	return d.call(ctx, http.MethodPost, "/containers/"+id+"/start", nil, nil)
}

func (d *Docker) kill(ctx context.Context, id string) error {
	err := d.call(ctx, http.MethodPost, "/containers/"+id+"/kill", nil, nil)
	if isNotFound(err) || isConflict(err) {
		return nil
	}
	return err
}

func isConflict(err error) bool {
	var api *apiError
	return errors.As(err, &api) && api.Status == http.StatusConflict
}

func (d *Docker) remove(ctx context.Context, id string) error {
	err := d.call(ctx, http.MethodDelete, "/containers/"+id+"?force=1&v=1", nil, nil)
	if isNotFound(err) || isConflict(err) {
		return nil
	}
	return err
}

func (d *Docker) wait(ctx context.Context, id string) (int, error) {
	var status struct {
		StatusCode int `json:"StatusCode"`
	}
	err := d.call(ctx, http.MethodPost, "/containers/"+id+"/wait?condition=next-exit", nil, &status)
	return status.StatusCode, err
}

type attachment struct {
	conn   net.Conn
	reader *bufio.Reader
}

func (d *Docker) attach(ctx context.Context, id string) (*attachment, error) {
	conn, err := d.dial(ctx, "unix", d.socket)
	if err != nil {
		return nil, err
	}
	request := "POST " + dockerAPI + "/containers/" + id + "/attach?stream=1&stdin=1&stdout=1&stderr=1 HTTP/1.1\r\n" +
		"Host: docker\r\nConnection: Upgrade\r\nUpgrade: tcp\r\nContent-Length: 0\r\n\r\n"
	if _, err := io.WriteString(conn, request); err != nil {
		conn.Close()
		return nil, err
	}
	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, nil)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols && resp.StatusCode != http.StatusOK {
		conn.Close()
		return nil, &apiError{Status: resp.StatusCode, Message: "attach failed"}
	}
	return &attachment{conn: conn, reader: reader}, nil
}

func (a *attachment) send(data []byte) error {
	if _, err := a.conn.Write(data); err != nil {
		return err
	}
	if closer, ok := a.conn.(interface{ CloseWrite() error }); ok {
		return closer.CloseWrite()
	}
	return nil
}

type tailBuffer struct {
	data      []byte
	limit     int
	truncated bool
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.data = append(t.data, p...)
	if len(t.data) > 2*t.limit {
		t.truncated = true
		t.data = append(t.data[:0], t.data[len(t.data)-t.limit:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) Bytes() []byte {
	if len(t.data) > t.limit {
		t.truncated = true
		return t.data[len(t.data)-t.limit:]
	}
	return t.data
}

func demultiplex(r io.Reader, stdout, stderr io.Writer) error {
	header := make([]byte, frameHeaderLength)
	for {
		if _, err := io.ReadFull(r, header); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
		size := int64(binary.BigEndian.Uint32(header[4:]))
		target := stdout
		if header[0] == stderrStream {
			target = stderr
		}
		if _, err := io.CopyN(target, r, size); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func (d *Docker) RemoveOrphans(ctx context.Context) (int, error) {
	filters, _ := json.Marshal(map[string][]string{"label": {JobLabel, OriginLabel + "=" + ServerOrigin}})
	var containers []struct {
		ID string `json:"Id"`
	}
	if err := d.call(ctx, http.MethodGet, "/containers/json?all=1&filters="+url.QueryEscape(string(filters)), nil, &containers); err != nil {
		return 0, err
	}
	removed := 0
	for _, container := range containers {
		if err := d.remove(ctx, container.ID); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

func (d *Docker) ImageExists(ctx context.Context, image string) (bool, error) {
	err := d.call(ctx, http.MethodGet, "/images/"+url.PathEscape(image)+"/json", nil, nil)
	if isNotFound(err) {
		return false, nil
	}
	return err == nil, err
}

func (d *Docker) Pull(ctx context.Context, image string) error {
	name, tag := splitImage(image)
	resp, err := d.do(ctx, http.MethodPost, "/images/create?fromImage="+url.QueryEscape(name)+"&tag="+url.QueryEscape(tag), nil, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return streamError(resp.Body)
}

func (d *Docker) Build(ctx context.Context, contextDir, tag string, exclude []string) error {
	archive, err := tarDir(contextDir, exclude)
	if err != nil {
		return err
	}
	resp, err := d.do(ctx, http.MethodPost, "/build?rm=1&forcerm=1&t="+url.QueryEscape(tag), bytes.NewReader(archive), "application/x-tar")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return streamError(resp.Body)
}

func (d *Docker) HasPath(ctx context.Context, image, path string) (bool, error) {
	id, err := d.create(ctx, ContainerConfig{Image: image, Cmd: []string{"true"}, Labels: map[string]string{JobLabel: "inspect"}})
	if err != nil {
		return false, err
	}
	defer d.remove(context.WithoutCancel(ctx), id)
	err = d.call(ctx, http.MethodHead, "/containers/"+id+"/archive?path="+url.QueryEscape(path), nil, nil)
	if isNotFound(err) {
		return false, nil
	}
	return err == nil, err
}

func splitImage(image string) (string, string) {
	slash := strings.LastIndex(image, "/")
	if colon := strings.LastIndex(image, ":"); colon > slash {
		return image[:colon], image[colon+1:]
	}
	return image, "latest"
}

func streamError(body io.Reader) error {
	decoder := json.NewDecoder(body)
	for {
		var message struct {
			Error       string `json:"error"`
			ErrorDetail struct {
				Message string `json:"message"`
			} `json:"errorDetail"`
		}
		if err := decoder.Decode(&message); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if message.Error != "" {
			return errors.New(message.Error)
		}
	}
}

func tarDir(dir string, exclude []string) ([]byte, error) {
	var buf bytes.Buffer
	writer := tar.NewWriter(&buf)
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil || rel == "." {
			return err
		}
		rel = filepath.ToSlash(rel)
		for _, skipped := range exclude {
			if rel == skipped || strings.HasPrefix(rel, skipped+"/") {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() && !info.IsDir() {
			return nil
		}
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = rel
		header.Uid, header.Gid, header.Uname, header.Gname = 0, 0, "", ""
		header.ModTime = time.Unix(0, 0)
		if err := writer.WriteHeader(header); err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		_, err = io.Copy(writer, file)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
