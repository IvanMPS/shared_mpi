package storage

import (
	"database/sql"
	"time"

	_ "modernc.org/sqlite"
	"plc-bridge/server/domain"
)

type SQLiteRepo struct {
	db *sql.DB
}

func NewSQLiteRepo(path string) (*SQLiteRepo, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	r := &SQLiteRepo{db: db}
	return r, r.migrate()
}

func (r *SQLiteRepo) migrate() error {
	_, err := r.db.Exec(`
	CREATE TABLE IF NOT EXISTS adapters (
		id TEXT PRIMARY KEY,
		agent_id TEXT NOT NULL,
		name TEXT NOT NULL,
		type TEXT NOT NULL,
		connection_type TEXT DEFAULT 'ethernet',
		plc_ip TEXT DEFAULT '',
		port TEXT,
		baud_rate INTEGER DEFAULT 9600,
		data_bits INTEGER DEFAULT 8,
		parity TEXT DEFAULT 'N',
		stop_bits REAL DEFAULT 1,
		host TEXT,
		tcp_port INTEGER,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS tags (
		id TEXT PRIMARY KEY,
		adapter_id TEXT NOT NULL,
		name TEXT NOT NULL,
		type TEXT NOT NULL,
		address INTEGER NOT NULL DEFAULT 0,
		area TEXT DEFAULT '',
		db_number INTEGER DEFAULT 0,
		s7_type TEXT DEFAULT '',
		bit_offset INTEGER DEFAULT 0,
		poll_interval INTEGER DEFAULT 5,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS tag_values (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		tag_id TEXT NOT NULL,
		value REAL NOT NULL,
		error TEXT,
		timestamp DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS tunnels (
		id TEXT PRIMARY KEY,
		adapter_id TEXT NOT NULL,
		virtual_port TEXT NOT NULL,
		internal_port TEXT NOT NULL,
		status TEXT NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_tag_values_tag_id ON tag_values(tag_id, timestamp);
	`)
	if err != nil {
		return err
	}
	// Non-destructive migrations for existing databases.
	r.db.Exec(`ALTER TABLE adapters ADD COLUMN connection_type TEXT DEFAULT 'ethernet'`)
	r.db.Exec(`ALTER TABLE adapters ADD COLUMN plc_ip TEXT DEFAULT ''`)
	r.db.Exec(`ALTER TABLE tags ADD COLUMN area TEXT DEFAULT ''`)
	r.db.Exec(`ALTER TABLE tags ADD COLUMN db_number INTEGER DEFAULT 0`)
	r.db.Exec(`ALTER TABLE tags ADD COLUMN s7_type TEXT DEFAULT ''`)
	r.db.Exec(`ALTER TABLE tags ADD COLUMN bit_offset INTEGER DEFAULT 0`)
	return nil
}

// --- Adapter ---

func (r *SQLiteRepo) Save(a *domain.Adapter) error {
	_, err := r.db.Exec(`INSERT INTO adapters
		(id,agent_id,name,type,connection_type,plc_ip,port,baud_rate,data_bits,parity,stop_bits,host,tcp_port,created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		a.ID, a.AgentID, a.Name, string(a.Type), a.ConnectionType, a.PlcIP,
		a.Port, a.BaudRate, a.DataBits, a.Parity, a.StopBits,
		a.Host, a.TCPPort, a.CreatedAt)
	return err
}

func (r *SQLiteRepo) FindAll() ([]*domain.Adapter, error) {
	rows, err := r.db.Query(`SELECT id,agent_id,name,type,connection_type,plc_ip,port,baud_rate,data_bits,parity,stop_bits,host,tcp_port,created_at FROM adapters`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.Adapter
	for rows.Next() {
		a := &domain.Adapter{}
		err = rows.Scan(&a.ID, &a.AgentID, &a.Name, &a.Type, &a.ConnectionType, &a.PlcIP,
			&a.Port, &a.BaudRate, &a.DataBits, &a.Parity, &a.StopBits,
			&a.Host, &a.TCPPort, &a.CreatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

func (r *SQLiteRepo) FindByID(id string) (*domain.Adapter, error) {
	a := &domain.Adapter{}
	err := r.db.QueryRow(`SELECT id,agent_id,name,type,connection_type,plc_ip,port,baud_rate,data_bits,parity,stop_bits,host,tcp_port,created_at FROM adapters WHERE id=?`, id).
		Scan(&a.ID, &a.AgentID, &a.Name, &a.Type, &a.ConnectionType, &a.PlcIP,
			&a.Port, &a.BaudRate, &a.DataBits, &a.Parity, &a.StopBits,
			&a.Host, &a.TCPPort, &a.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return a, err
}

func (r *SQLiteRepo) Update(a *domain.Adapter) error {
	_, err := r.db.Exec(`UPDATE adapters SET name=?,type=?,connection_type=?,plc_ip=?,port=?,baud_rate=?,data_bits=?,parity=?,stop_bits=?,host=?,tcp_port=? WHERE id=?`,
		a.Name, a.Type, a.ConnectionType, a.PlcIP, a.Port, a.BaudRate, a.DataBits, a.Parity, a.StopBits, a.Host, a.TCPPort, a.ID)
	return err
}

func (r *SQLiteRepo) Delete(id string) error {
	_, err := r.db.Exec(`DELETE FROM adapters WHERE id=?`, id)
	return err
}

// --- Tag ---

func (r *SQLiteRepo) SaveTag(t *domain.Tag) error {
	_, err := r.db.Exec(
		`INSERT INTO tags (id,adapter_id,name,type,address,area,db_number,s7_type,bit_offset,poll_interval,created_at)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		t.ID, t.AdapterID, t.Name, string(t.Type),
		t.Address, t.Area, t.DBNumber, t.S7Type, t.BitOffset,
		t.PollInterval, t.CreatedAt)
	return err
}

const tagCols = `id,adapter_id,name,type,address,area,db_number,s7_type,bit_offset,poll_interval,created_at`

func scanTag(rows interface {
	Scan(...any) error
}, t *domain.Tag) error {
	return rows.Scan(&t.ID, &t.AdapterID, &t.Name, &t.Type,
		&t.Address, &t.Area, &t.DBNumber, &t.S7Type, &t.BitOffset,
		&t.PollInterval, &t.CreatedAt)
}

func (r *SQLiteRepo) FindAllTags() ([]*domain.Tag, error) {
	rows, err := r.db.Query(`SELECT ` + tagCols + ` FROM tags`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.Tag
	for rows.Next() {
		t := &domain.Tag{}
		if err := scanTag(rows, t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func (r *SQLiteRepo) FindTagsByAdapterID(adapterID string) ([]*domain.Tag, error) {
	rows, err := r.db.Query(`SELECT `+tagCols+` FROM tags WHERE adapter_id=?`, adapterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.Tag
	for rows.Next() {
		t := &domain.Tag{}
		if err := scanTag(rows, t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func (r *SQLiteRepo) FindTagByID(id string) (*domain.Tag, error) {
	t := &domain.Tag{}
	err := r.db.QueryRow(`SELECT `+tagCols+` FROM tags WHERE id=?`, id).
		Scan(&t.ID, &t.AdapterID, &t.Name, &t.Type,
			&t.Address, &t.Area, &t.DBNumber, &t.S7Type, &t.BitOffset,
			&t.PollInterval, &t.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return t, err
}

func (r *SQLiteRepo) DeleteTag(id string) error {
	_, err := r.db.Exec(`DELETE FROM tags WHERE id=?`, id)
	return err
}

// --- TagValue ---

func (r *SQLiteRepo) SaveTagValue(v *domain.TagValue) error {
	_, err := r.db.Exec(`INSERT INTO tag_values (tag_id,value,error,timestamp) VALUES (?,?,?,?)`,
		v.TagID, v.Value, v.Error, v.Timestamp)
	return err
}

func (r *SQLiteRepo) FindByTagID(tagID string, from, to time.Time) ([]*domain.TagValue, error) {
	rows, err := r.db.Query(`SELECT tag_id,value,error,timestamp FROM tag_values WHERE tag_id=? AND timestamp BETWEEN ? AND ? ORDER BY timestamp`,
		tagID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.TagValue
	for rows.Next() {
		v := &domain.TagValue{}
		if err := rows.Scan(&v.TagID, &v.Value, &v.Error, &v.Timestamp); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (r *SQLiteRepo) FindLatest(adapterID string) ([]*domain.TagValue, error) {
	rows, err := r.db.Query(`
		SELECT tv.tag_id, tv.value, tv.error, tv.timestamp
		FROM tag_values tv
		INNER JOIN (
			SELECT tag_id, MAX(timestamp) as max_ts FROM tag_values
			INNER JOIN tags ON tags.id = tag_values.tag_id
			WHERE tags.adapter_id = ?
			GROUP BY tag_id
		) latest ON tv.tag_id = latest.tag_id AND tv.timestamp = latest.max_ts`,
		adapterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.TagValue
	for rows.Next() {
		v := &domain.TagValue{}
		if err := rows.Scan(&v.TagID, &v.Value, &v.Error, &v.Timestamp); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// --- Tunnel ---

func (r *SQLiteRepo) SaveTunnel(t *domain.Tunnel) error {
	_, err := r.db.Exec(`INSERT INTO tunnels (id,adapter_id,virtual_port,internal_port,status,created_at) VALUES (?,?,?,?,?,?)`,
		t.ID, t.AdapterID, t.VirtualPort, t.InternalPort, string(t.Status), t.CreatedAt)
	return err
}

func (r *SQLiteRepo) FindAllTunnels() ([]*domain.Tunnel, error) {
	rows, err := r.db.Query(`SELECT id,adapter_id,virtual_port,internal_port,status,created_at FROM tunnels`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.Tunnel
	for rows.Next() {
		t := &domain.Tunnel{}
		if err := rows.Scan(&t.ID, &t.AdapterID, &t.VirtualPort, &t.InternalPort, &t.Status, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func (r *SQLiteRepo) FindTunnelByID(id string) (*domain.Tunnel, error) {
	t := &domain.Tunnel{}
	err := r.db.QueryRow(`SELECT id,adapter_id,virtual_port,internal_port,status,created_at FROM tunnels WHERE id=?`, id).
		Scan(&t.ID, &t.AdapterID, &t.VirtualPort, &t.InternalPort, &t.Status, &t.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return t, err
}

func (r *SQLiteRepo) UpdateTunnelStatus(id string, status domain.TunnelStatus) error {
	_, err := r.db.Exec(`UPDATE tunnels SET status=? WHERE id=?`, string(status), id)
	return err
}

func (r *SQLiteRepo) DeleteTunnel(id string) error {
	_, err := r.db.Exec(`DELETE FROM tunnels WHERE id=?`, id)
	return err
}
