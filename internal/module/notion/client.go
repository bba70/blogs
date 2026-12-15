package notion

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

const revisionProperty = "提交序号"

type client struct {
	token, dataSource string
	http              *http.Client
}
type submission struct {
	Page     string
	Revision int64
	Title    string
}

func (c client) call(ctx context.Context, method, path string, body any, out any) error {
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://api.notion.com/v1/"+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Notion-Version", "2026-03-11")
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return errors.New("无法连接 Notion")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Notion 返回 HTTP %d，请检查连接权限、数据源和提交序号属性", resp.StatusCode)
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, 8<<20+1))
	if err != nil || len(data) > 8<<20 || json.Unmarshal(data, out) != nil {
		return errors.New("Notion 响应不完整或过大")
	}
	return nil
}

func (c client) submissions(ctx context.Context, visit func(submission) error) error {
	query := map[string]any{"filter": map[string]any{"property": revisionProperty, "number": map[string]int{"greater_than": 0}}}
	for {
		var batch struct {
			Results []struct {
				ID         string
				Properties map[string]struct {
					Type   string
					Number json.Number
					Title  []struct {
						Text string `json:"plain_text"`
					}
				}
			}
			More   bool   `json:"has_more"`
			Cursor string `json:"next_cursor"`
		}
		if err := c.call(ctx, "POST", "data_sources/"+c.dataSource+"/query", query, &batch); err != nil {
			return err
		}
		for _, page := range batch.Results {
			revision, err := batchRevision(page.Properties[revisionProperty].Number)
			if err != nil {
				return err
			}
			var title strings.Builder
			for _, p := range page.Properties {
				if p.Type == "title" {
					for _, part := range p.Title {
						title.WriteString(part.Text)
					}
					break
				}
			}
			if err := visit(submission{page.ID, revision, strings.TrimSpace(title.String())}); err != nil {
				return err
			}
		}
		if !batch.More {
			return nil
		}
		if batch.Cursor == "" || query["start_cursor"] == batch.Cursor {
			return errors.New("Notion 分页游标无效")
		}
		query["start_cursor"] = batch.Cursor
	}
}
func batchRevision(n json.Number) (int64, error) {
	v, err := n.Int64()
	if err != nil || v <= 0 {
		return 0, errors.New("提交序号必须为正整数")
	}
	return v, nil
}

func (c client) markdown(ctx context.Context, s submission) (string, error) {
	if s.Title == "" || utf8.RuneCountInString(s.Title) > 255 {
		return "", errors.New("标题须为 1 至 255 个字符")
	}
	var page struct {
		Markdown  *string
		Truncated bool
		Unknown   []string `json:"unknown_block_ids"`
	}
	if err := c.call(ctx, "GET", "pages/"+url.PathEscape(s.Page)+"/markdown", nil, &page); err != nil {
		return "", err
	}
	if page.Markdown == nil || page.Truncated || len(page.Unknown) > 0 || strings.Contains(*page.Markdown, "<unknown ") {
		return "", errors.New("正文包含未读取的块，请检查页面权限和内容")
	}
	if len(*page.Markdown) > 2<<20 {
		return "", errors.New("正文超过 2 MiB")
	}
	return *page.Markdown, nil
}

func newClient(token, source string) client {
	return client{token, source, &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
