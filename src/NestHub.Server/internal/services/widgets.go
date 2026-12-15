package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"nesthub/internal/db"
	"time"
)

type Todo struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Done bool   `json:"done"`
}
type Widgets struct {
	NoteContent string     `json:"noteContent"`
	Todos       []Todo     `json:"todos"`
	UpdatedAt   *time.Time `json:"updatedAt"`
}

// Widgets optionally replaces the logged-in tenant's state and reads back database time.
func (s *PortalService) Widgets(ctx context.Context, id string, in *Widgets) (Widgets, error) {
	out := Widgets{Todos: []Todo{}}
	if in != nil {
		if err := s.writeWidgets(ctx, s.store.DB, id, in); err != nil {
			return out, err
		}
	}
	var raw string
	var at any
	err := s.store.Read().QueryRowContext(ctx, "SELECT COALESCE(note_content,''),COALESCE(todos_json,'[]'),updated_at FROM tenant_widgets WHERE tenant_id=?", id).Scan(&out.NoteContent, &raw, &at)
	if err == sql.ErrNoRows {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.UpdatedAt = db.NullTimePtr(at)
	err = json.Unmarshal([]byte(raw), &out.Todos)
	return out, err
}

// Use the restore transaction when replacing widgets alongside bookmarks.
func (s *PortalService) writeWidgets(ctx context.Context, exec interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, id string, in *Widgets) error {
	if RuneLen(in.NoteContent) > 16000 || len(in.NoteContent) > 65000 || len(in.Todos) > 100 {
		return BadRequest("便签或待办超出限制。")
	}
	for _, v := range in.Todos {
		if len(v.ID) > 64 || RuneLen(v.Text) > 200 {
			return BadRequest("待办文本或标识过长。")
		}
	}
	if in.Todos == nil {
		in.Todos = []Todo{}
	}
	data, err := json.Marshal(in.Todos)
	if err != nil {
		return err
	}
	if len(data) > 65000 {
		return BadRequest("待办数据体积超出限制。")
	}
	q := "INSERT INTO tenant_widgets(tenant_id,note_content,todos_json,updated_at) VALUES(?,?,?,?) "
	if s.store.Dialect == db.DialectSQLite {
		q += "ON CONFLICT(tenant_id) DO UPDATE SET note_content=excluded.note_content,todos_json=excluded.todos_json,updated_at=excluded.updated_at"
	} else {
		q += "ON DUPLICATE KEY UPDATE note_content=VALUES(note_content),todos_json=VALUES(todos_json),updated_at=VALUES(updated_at)"
	}
	if _, err = exec.ExecContext(ctx, q, id, in.NoteContent, string(data), s.store.TimeArg(time.Now().UTC())); err != nil {
		return err
	}
	return nil
}
