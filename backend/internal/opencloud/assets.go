package opencloud

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
)

// The Assets API is a one-file-per-request multipart upload. It is not universe scoped
// and draws its own Roblox budget, so it does not go through the data store limiters.
// An audio upload may be up to 20 MB and takes far longer than the 60 s the data store
// client allows, which is why it uses c.asset (5 min) instead of c.http.

// MaxAssetBytes is Roblox's per-asset file limit.
const MaxAssetBytes = 20 << 20

// Creator is who owns the new asset. Exactly one of the ids is set: a user id uploads
// as that person (the API key must belong to them), a group id uploads as the community.
type Creator struct {
	UserID  string `json:"userId,omitempty"`
	GroupID string `json:"groupId,omitempty"`
}

func (c Creator) valid() bool { return c.UserID != "" || c.GroupID != "" }

// IDString accepts a JSON string or a bare number: Roblox sends 64-bit asset ids as
// strings in some places and as numbers in others.
type IDString string

func (s *IDString) UnmarshalJSON(b []byte) error {
	v := strings.TrimSpace(string(b))
	if v == "null" {
		*s = ""
		return nil
	}
	*s = IDString(strings.Trim(v, `"`))
	return nil
}

func (s IDString) String() string { return string(s) }

type OperationError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type ModerationResult struct {
	ModerationState string `json:"moderationState"`
}

// Asset is the asset resource returned inside a finished operation.
type Asset struct {
	Path               string            `json:"path"`
	AssetID            IDString          `json:"assetId"`
	AssetType          string            `json:"assetType"`
	DisplayName        string            `json:"displayName"`
	Description        string            `json:"description"`
	RevisionID         string            `json:"revisionId"`
	RevisionCreateTime string            `json:"revisionCreateTime"`
	ModerationResult   *ModerationResult `json:"moderationResult,omitempty"`
	State              string            `json:"state,omitempty"`
}

// Operation is what CreateAsset answers with: the upload runs on Roblox's side and the
// asset id only appears once Done is true.
type Operation struct {
	Path        string          `json:"path"`
	OperationID string          `json:"operationId"`
	Done        bool            `json:"done"`
	Error       *OperationError `json:"error,omitempty"`
	Response    *Asset          `json:"response,omitempty"`
}

// ID returns the operation id, whatever shape Roblox used.
func (o *Operation) ID() string {
	if o.OperationID != "" {
		return o.OperationID
	}
	return strings.TrimPrefix(o.Path, "operations/")
}

// Failed reports the reason the operation failed; "" means it did not.
func (o *Operation) Failed() string {
	if o.Error == nil {
		return ""
	}
	if o.Error.Message != "" {
		return o.Error.Message
	}
	return o.Error.Code
}

// Moderation is the moderation state of a finished asset, or "".
func (a *Asset) Moderation() string {
	if a == nil || a.ModerationResult == nil {
		return ""
	}
	return a.ModerationResult.ModerationState
}

type CreateAssetRequest struct {
	AssetType   string  // "Audio"
	DisplayName string
	Description string
	Creator     Creator
	FilePath    string
	ContentType string // "audio/mpeg"
}

// CreateAsset uploads one file and returns the operation to poll.
func (c *Client) CreateAsset(ctx context.Context, req CreateAssetRequest) (*Operation, error) {
	if req.AssetType == "" || strings.TrimSpace(req.DisplayName) == "" {
		return nil, fmt.Errorf("assetType dan displayName wajib diisi")
	}
	if !req.Creator.valid() {
		return nil, fmt.Errorf("creator userId atau groupId wajib diisi")
	}
	f, err := os.Open(req.FilePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, fmt.Errorf("%s adalah folder, bukan file", req.FilePath)
	}
	if st.Size() > MaxAssetBytes {
		return nil, fmt.Errorf("%s berukuran %s, batas Roblox %s", filepath.Base(req.FilePath), humanBytes(st.Size()), humanBytes(MaxAssetBytes))
	}
	if st.Size() == 0 {
		return nil, fmt.Errorf("%s kosong", filepath.Base(req.FilePath))
	}

	meta, err := json.Marshal(map[string]any{
		"assetType":   req.AssetType,
		"displayName": req.DisplayName,
		"description": req.Description,
		"creationContext": map[string]any{
			"creator": req.Creator,
		},
	})
	if err != nil {
		return nil, err
	}

	// Build the multipart body in memory: 20 MB is the hard ceiling, so this stays small.
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if err := mw.WriteField("request", string(meta)); err != nil {
		return nil, err
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf("form-data; name=%q; filename=%q", "fileContent", filepath.Base(req.FilePath)))
	h.Set("Content-Type", req.ContentType)
	part, err := mw.CreatePart(h)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(part, f); err != nil {
		return nil, err
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}

	var out Operation
	if err := c.doAsset(ctx, http.MethodPost, "/assets/v1/assets", mw.FormDataContentType(), body.Bytes(), &out); err != nil {
		return nil, err
	}
	if out.ID() == "" {
		return nil, fmt.Errorf("Roblox menerima upload tetapi tidak mengembalikan operation id")
	}
	return &out, nil
}

// GetOperation polls one upload until Done is true.
func (c *Client) GetOperation(ctx context.Context, id string) (*Operation, error) {
	var out Operation
	if err := c.doAsset(ctx, http.MethodGet, "/assets/v1/operations/"+Seg(id), "", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetAsset reads asset metadata (used to refresh the moderation state later).
func (c *Client) GetAsset(ctx context.Context, assetID string) (*Asset, error) {
	var out Asset
	if err := c.doAsset(ctx, http.MethodGet, "/assets/v1/assets/"+Seg(assetID), "", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ArchiveAsset hides an asset from Roblox: it disappears from the site and stops working
// in experiences, but RestoreAsset can bring it back. Not every asset type is archivable
// (an Image answers "not an archivable asset type"), while Audio works.
func (c *Client) ArchiveAsset(ctx context.Context, assetID string) (*Asset, error) {
	var out Asset
	if err := c.doAsset(ctx, http.MethodPost, "/assets/v1/assets/"+Seg(assetID)+":archive", "", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RestoreAsset undoes ArchiveAsset.
func (c *Client) RestoreAsset(ctx context.Context, assetID string) (*Asset, error) {
	var out Asset
	if err := c.doAsset(ctx, http.MethodPost, "/assets/v1/assets/"+Seg(assetID)+":restore", "", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// doAsset sends one Assets API call. Only 429 is retried: a retried create could make a
// second asset, and Roblox answers 400/403 straight away.
func (c *Client) doAsset(ctx context.Context, method, path, contentType string, payload []byte, out any) error {
	const maxAttempts = 4
	u := Base + path
	for attempt := 1; ; attempt++ {
		var body io.Reader
		if payload != nil {
			body = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, u, body)
		if err != nil {
			return err
		}
		req.Header.Set("x-api-key", c.key)
		req.Header.Set("Accept", "application/json")
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		resp, err := c.asset.Do(req)
		if err != nil {
			if ctx.Err() != nil || attempt >= maxAttempts {
				return err
			}
			if !sleep(ctx, backoff(attempt, 0)) {
				return ctx.Err()
			}
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if readErr != nil {
			return readErr
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if out == nil || len(bytes.TrimSpace(data)) == 0 {
				return nil
			}
			return json.Unmarshal(data, out)
		}
		if resp.StatusCode == http.StatusTooManyRequests && attempt < maxAttempts {
			if !sleep(ctx, backoff(attempt, retryAfter(resp.Header.Get("Retry-After")))) {
				return ctx.Err()
			}
			continue
		}
		return &APIError{Status: resp.StatusCode, Method: method, Path: path, Body: string(data)}
	}
}

// humanBytes renders a size for error messages.
func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
