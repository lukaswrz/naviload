package main

import (
	"archive/zip"
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/delucks/go-subsonic"
	"github.com/urfave/cli/v3"
	"golang.org/x/term"
	"hack.moontide.ink/lukas/u/binfo"
)

var bi = binfo.MustGet()

func main() {
	var (
		instance, target string
	)

	cli.VersionPrinter = func(cmd *cli.Command) {
		_, _ = fmt.Fprintf(
			cmd.Root().Writer,
			"%s\n",
			bi.Summarize(
				cmd.Name,
				cmd.Version,
				binfo.Full,
			),
		)
	}

	app := &cli.Command{
		Name:    "naviload",
		Usage:   "download starred albums from a Subsonic server",
		Version: bi.Module.Version,
		Arguments: []cli.Argument{
			&cli.StringArg{
				Name:        "instance",
				UsageText:   "source instance",
				Destination: &instance,
			},
			&cli.StringArg{
				Name:        "target",
				UsageText:   "target directory",
				Destination: &target,
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) (err error) {
			if instance == "" {
				err = errors.New("please specify the source instance")
				return
			}

			if target == "" {
				err = errors.New("please specify the target directory")
				return
			}

			if cmd.Args().Len() > 0 {
				err = errors.New("too many arguments")
				return
			}

			err = os.MkdirAll(target, 0777)
			if err != nil {
				return
			}

			fmt.Fprint(cmd.ErrWriter, "user: ")
			ur := bufio.NewReader(os.Stdin)
			u, err := ur.ReadString('\n')
			if err != nil {
				return err
			}
			u = strings.TrimSpace(u)
			if len(u) == 0 {
				return errors.New("no user provided")
			}

			fmt.Fprint(cmd.ErrWriter, "password: ")
			p, err := term.ReadPassword(syscall.Stdin)
			fmt.Fprintln(cmd.ErrWriter, "")
			if err != nil {
				return err
			}
			if len(p) == 0 {
				return errors.New("no password provided")
			}

			hc := &http.Client{
				Timeout: 60 * time.Second,
			}
			c := subsonic.Client{
				Client:       hc,
				BaseUrl:      instance,
				User:         u,
				ClientName:   "naviload",
				PasswordAuth: true,
			}

			err = c.Authenticate(string(p))
			if err != nil {
				return err
			}

			return run(c, target, cmd.Writer, cmd.ErrWriter)
		},
	}

	if err := app.Run(context.Background(), os.Args); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %s\n", err)
		os.Exit(1)
	}
}

func run(c subsonic.Client, target string, w io.Writer, ew io.Writer) error {
	fmt.Fprintln(w, "fetching albums...")
	albums, err := fetch(c)
	if err != nil {
		return err
	}

	if len(albums) == 0 {
		return errors.New("no albums received")
	}

	fmt.Fprintf(w, "received %d albums\n", len(albums))

	for _, album := range albums {
		fmt.Fprintf(w, "downloading %s (%s - %s)...\n", album.ID, album.Artist, album.Title)
		err := download(c, album, target)
		if err != nil {
			return err
		}
	}

	return nil
}

func fetch(c subsonic.Client) ([]*subsonic.Child, error) {
	var albums []*subsonic.Child
	size := 100
	for off := 0; ; off += size {
		new, err := c.GetAlbumList("starred", map[string]string{
			"size":   strconv.FormatInt(int64(size), 10),
			"offset": strconv.FormatInt(int64(off), 10),
		})
		if err != nil {
			return []*subsonic.Child{}, err
		}
		if len(new) == 0 {
			break
		}
		albums = slices.Concat(albums, new)
		if len(new) < size {
			break
		}
	}

	return albums, nil
}

func download(c subsonic.Client, child *subsonic.Child, target string) error {
	t, err := os.CreateTemp(os.TempDir(), "naviload*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(t.Name())

	body, err := c.Download(child.ID)
	if err != nil {
		t.Close()
		return err
	}
	defer body.Close()

	_, err = io.Copy(t, body)
	if err != nil {
		t.Close()
		return err
	}

	if err := t.Close(); err != nil {
		return err
	}

	zr, err := zip.OpenReader(t.Name())
	if err != nil {
		return err
	}
	defer zr.Close()

	artist := strings.NewReplacer(
		"/", "_",
		"\\", "_",
	).Replace(child.Artist)

	dstd := filepath.Join(target, artist)

	if err := os.MkdirAll(dstd, 0777); err != nil {
		return err
	}

	root, err := os.OpenRoot(dstd)
	if err != nil {
		return err
	}
	defer root.Close()

	for _, f := range zr.File {
		if strings.Contains(f.Name, "\\") {
			return fmt.Errorf("invalid ZIP entry path: %s", f.Name)
		}

		name := filepath.Clean(filepath.FromSlash(f.Name))
		if !filepath.IsLocal(name) {
			return fmt.Errorf("invalid ZIP entry path: %s", f.Name)
		}

		mode := f.Mode()
		if !mode.IsDir() && !mode.IsRegular() {
			return fmt.Errorf("unsupported ZIP entry type: %s (%s)", f.Name, mode.Type())
		}

		if f.FileInfo().IsDir() {
			if err := root.MkdirAll(name, 0777); err != nil {
				return err
			}
			continue
		}

		if err := root.MkdirAll(filepath.Dir(name), 0777); err != nil {
			return err
		}

		if err := extract(root, f, name); err != nil {
			return err
		}
	}

	return nil
}

func extract(root *os.Root, zf *zip.File, name string) error {
	f, err := zf.Open()
	if err != nil {
		return err
	}
	defer f.Close()

	df, err := root.OpenFile(
		name,
		os.O_WRONLY|os.O_CREATE|os.O_TRUNC,
		zf.Mode().Perm(),
	)
	if err != nil {
		return fmt.Errorf("create output file %s: %w", name, err)
	}
	defer df.Close()

	if _, err := io.Copy(df, f); err != nil {
		return fmt.Errorf("copy ZIP file data for %s: %w", zf.Name, err)
	}

	return nil
}
