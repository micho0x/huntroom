package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/gofrs/flock"
)

var ErrNotFound = errors.New("not found")

type Store struct {
	dir  string
	lock *flock.Flock
}

func New() (*Store, error) {
	dir := strings.TrimSpace(os.Getenv("HUNTROOM_HOME"))
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return nil, fmt.Errorf("resolve user config directory: %w", err)
		}
		dir = filepath.Join(base, "huntroom")
	}
	return NewAt(dir)
}

func NewAt(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, fmt.Errorf("secure data directory: %w", err)
	}
	return &Store{dir: dir, lock: flock.New(filepath.Join(dir, "huntroom.lock"))}, nil
}

func (s *Store) Dir() string         { return s.dir }
func (s *Store) ConfigPath() string  { return filepath.Join(s.dir, "config.json") }
func (s *Store) RoomsPath() string   { return filepath.Join(s.dir, "rooms.json") }
func (s *Store) SessionPath() string { return filepath.Join(s.dir, "session.json") }

func (s *Store) Lock() error {
	file, err := os.OpenFile(s.lock.Path(), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("create lock file: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close lock file: %w", err)
	}
	if err := os.Chmod(s.lock.Path(), 0o600); err != nil {
		return fmt.Errorf("secure lock file: %w", err)
	}
	if err := s.lock.Lock(); err != nil {
		return fmt.Errorf("lock HuntRoom data: %w", err)
	}
	return nil
}

func (s *Store) Unlock() error {
	if err := s.lock.Unlock(); err != nil {
		return fmt.Errorf("unlock HuntRoom data: %w", err)
	}
	return nil
}

func (s *Store) LoadConfig() (Config, error) {
	var cfg Config
	if err := readJSON(s.ConfigPath(), &cfg); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DefaultConfig(), nil
		}
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	if cfg.SchemaVersion == 0 {
		cfg.SchemaVersion = CurrentSchemaVersion
	}
	if cfg.SchemaVersion != CurrentSchemaVersion {
		return Config{}, fmt.Errorf("unsupported config schema version %d", cfg.SchemaVersion)
	}
	if cfg.DefaultTopics == nil {
		cfg.DefaultTopics = []string{}
	}
	if cfg.BotRights == "" {
		cfg.BotRights = "full"
	}
	return cfg, nil
}

func (s *Store) SaveConfig(cfg Config) error {
	cfg.SchemaVersion = CurrentSchemaVersion
	return writeJSONAtomic(s.ConfigPath(), cfg)
}

func (s *Store) LoadRooms() (Rooms, error) {
	rooms := Rooms{}
	if err := readJSON(s.RoomsPath(), &rooms); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return rooms, nil
		}
		return nil, fmt.Errorf("read rooms: %w", err)
	}
	if rooms == nil {
		rooms = Rooms{}
	}
	return rooms, nil
}

func (s *Store) SaveRooms(rooms Rooms) error {
	if rooms == nil {
		rooms = Rooms{}
	}
	return writeJSONAtomic(s.RoomsPath(), rooms)
}

func (s *Store) SaveRoom(room RoomRecord) error {
	rooms, err := s.LoadRooms()
	if err != nil {
		return err
	}
	if room.Topics == nil {
		room.Topics = map[string]int{}
	}
	for key, existing := range rooms {
		if strings.EqualFold(key, room.Name) || strings.EqualFold(existing.Name, room.Name) {
			delete(rooms, key)
		}
	}
	rooms[room.Name] = room
	return s.SaveRooms(rooms)
}

func (s *Store) FindRoom(name string) (string, RoomRecord, error) {
	rooms, err := s.LoadRooms()
	if err != nil {
		return "", RoomRecord{}, err
	}
	for key, room := range rooms {
		if strings.EqualFold(key, name) || strings.EqualFold(room.Name, name) {
			return key, room, nil
		}
	}
	return "", RoomRecord{}, ErrNotFound
}

func readJSON(path string, target any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("empty JSON file: %w", io.ErrUnexpectedEOF)
		}
		return err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("unexpected trailing JSON data")
		}
		return err
	}
	return nil
}

func writeJSONAtomic(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode JSON: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	file, err := os.CreateTemp(dir, ".huntroom-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return fmt.Errorf("secure temporary file: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return fmt.Errorf("write temporary file: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("sync temporary file: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close temporary file: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replace %s: %w", filepath.Base(path), err)
	}
	if dirFile, err := os.Open(dir); err == nil {
		_ = dirFile.Sync()
		_ = dirFile.Close()
	}
	return nil
}
