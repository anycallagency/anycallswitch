package jobs

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"anycall-switch/internal/text"
)

// Backups writes gzipped SQL dumps of the database into Dir.
type Backups struct {
	Dir string
	DSN string
}

type BackupFile struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	Created time.Time `json:"created_at"`
}

var backupName = regexp.MustCompile(`^anycall-\d{8}-\d{6}\.sql\.gz$`)

// ValidName stops path tricks in download and delete requests.
func ValidName(name string) bool { return backupName.MatchString(name) }

func dumpTool() (string, error) {
	for _, n := range []string{"mariadb-dump", "mysqldump"} {
		if p, err := exec.LookPath(n); err == nil {
			return p, nil
		}
	}
	return "", errors.New("mariadb-dump is not installed")
}

// Create dumps the whole database and returns the file name.
func (b *Backups) Create(ctx context.Context) (string, error) {
	tool, err := dumpTool()
	if err != nil {
		return "", err
	}
	cfg, err := mysql.ParseDSN(b.DSN)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(b.Dir, 0o750); err != nil {
		return "", err
	}
	// credentials go in a private options file, never on the command line
	opt, err := os.CreateTemp(b.Dir, ".dump-*.cnf")
	if err != nil {
		return "", err
	}
	defer os.Remove(opt.Name())
	opt.Chmod(0o600)
	fmt.Fprintf(opt, "[client]\nuser=%s\n", cfg.User)
	if cfg.Passwd != "" {
		fmt.Fprintf(opt, "password=\"%s\"\n", strings.ReplaceAll(strings.ReplaceAll(cfg.Passwd, `\`, `\\`), `"`, `\"`))
	}
	if cfg.Net == "unix" {
		fmt.Fprintf(opt, "socket=%s\n", cfg.Addr)
	} else if host, port, ok := strings.Cut(cfg.Addr, ":"); ok {
		fmt.Fprintf(opt, "host=%s\nport=%s\n", host, port)
	}
	opt.Close()

	name := "anycall-" + time.Now().UTC().Format("20060102-150405") + ".sql.gz"
	tmp := filepath.Join(b.Dir, "."+name+".part")
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return "", err
	}
	gz := gzip.NewWriter(out)
	cmd := exec.CommandContext(ctx, tool, "--defaults-file="+opt.Name(), "--single-transaction", "--quick",
		"--routines", "--no-tablespaces", "--skip-lock-tables", cfg.DBName)
	cmd.Stdout = gz
	var stderr strings.Builder
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	gz.Close()
	out.Close()
	if runErr != nil {
		os.Remove(tmp)
		msg := strings.TrimSpace(stderr.String())
		msg = text.Cut(msg, 200)
		return "", fmt.Errorf("backup failed: %v %s", runErr, msg)
	}
	return name, os.Rename(tmp, filepath.Join(b.Dir, name))
}

// List returns the backups, newest first.
func (b *Backups) List() ([]BackupFile, error) {
	entries, err := os.ReadDir(b.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return []BackupFile{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []BackupFile{}
	for _, e := range entries {
		if !ValidName(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, BackupFile{Name: e.Name(), Size: info.Size(), Created: info.ModTime().UTC()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

// Open returns a backup for download.
func (b *Backups) Open(name string) (io.ReadCloser, int64, error) {
	if !ValidName(name) {
		return nil, 0, os.ErrNotExist
	}
	f, err := os.Open(filepath.Join(b.Dir, name))
	if err != nil {
		return nil, 0, err
	}
	st, _ := f.Stat()
	return f, st.Size(), nil
}

func (b *Backups) Delete(name string) error {
	if !ValidName(name) {
		return os.ErrNotExist
	}
	return os.Remove(filepath.Join(b.Dir, name))
}

// Prune keeps the newest `keep` backups.
func (b *Backups) Prune(keep int) error {
	if keep <= 0 {
		return nil
	}
	list, err := b.List()
	if err != nil {
		return err
	}
	for i := keep; i < len(list); i++ {
		if err := b.Delete(list[i].Name); err != nil {
			return err
		}
	}
	return nil
}
