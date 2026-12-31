package config

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"go.yaml.in/yaml/v4"
)

// Variables overridden with ldflags.
var (
	// Name of the command, overridden as ldflag. The project itself is named nas-cli.
	AppName = "nas"

	// Build timestamp, overridden as ldflag.
	BuildDate = "N/A"

	// Compiler toolchain that was used to build the binary.
	Compiler = fmt.Sprintf("%s/%s", runtime.Compiler, runtime.Version())

	// Last git commit hash, overridden as ldflag.
	GitCommit = "0000000000000000000000000000000000000000"

	// System OS and architecture the binary is built for.
	Platform = fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH)

	// Version is the Calendar Versioning string, overridden as ldflag.
	Version = "latest"
)

const (
	// DirectoryMode is the default mode to apply to directories.
	DirectoryMode os.FileMode = 0755

	// ExecutableMode is the default mode for executable files.
	ExecutableMode os.FileMode = 0755

	// FileMode is the default mode to apply to files.
	FileMode os.FileMode = 0644

	// SecretFileMode is the mode for files holding credentials, readable by their owner only.
	SecretFileMode os.FileMode = 0600

	KeyNASFQDN             string = "nas.fqdn"
	KeyParakeetModel       string = "parakeet.model"
	KeyPlexAPIURL          string = "plex.api.url"
	KeyPlexAPIToken        string = "plex.api.token"
	KeySCPChownGID         string = "scp.chown.gid"
	KeySCPChownGroup       string = "scp.chown.group"
	KeySCPChownUID         string = "scp.chown.uid"
	KeySCPChownUser        string = "scp.chown.user"
	KeySCPDestAnimesPaths  string = "scp.dest.animespaths"
	KeySCPDestMoviesPaths  string = "scp.dest.moviespaths"
	KeySCPDestTVShowsPaths string = "scp.dest.tvshowspaths"
	KeySSHClientKnownHosts string = "ssh.client.knownhosts"
	KeySSHClientPrivateKey string = "ssh.client.privatekey"
	KeySSHHost             string = "ssh.host"
	KeySSHPort             string = "ssh.port"
	KeySSHUser             string = "ssh.user"
	KeyTermRefreshInterval string = "term.refreshinterval"
	KeyTMDBAPIKey          string = "tmdb.api.key"
)

var (
	// GID is the processed files group to set.
	GID int

	// Configuration directory.
	Dir string

	// Configuration file name.
	Filename string = ".nascliconfig"

	// Configuration keys in INI file order.
	OrderedKeys = []string{
		KeyNASFQDN,
		KeyParakeetModel,
		KeyPlexAPIURL,
		KeyPlexAPIToken,
		KeySCPChownGID,
		KeySCPChownGroup,
		KeySCPChownUID,
		KeySCPChownUser,
		KeySCPDestAnimesPaths,
		KeySCPDestMoviesPaths,
		KeySCPDestTVShowsPaths,
		KeySSHHost,
		KeySSHPort,
		KeySSHUser,
		KeySSHClientKnownHosts,
		KeySSHClientPrivateKey,
		KeyTermRefreshInterval,
		KeyTMDBAPIKey,
	}

	// ErrLoad is set when the configuration file exists but cannot be read.
	ErrLoad error

	// UID is the processed files owner to set.
	UID int

	// WD is the working directory's absolute path.
	WD string
)

func init() {
	Dir, _ = os.UserHomeDir()
	cobra.OnInitialize(func() {
		viper.SetConfigName(Filename)
		viper.AddConfigPath(Dir)
		viper.SetConfigType("yaml")
		viper.AutomaticEnv()
		if err := viper.ReadInConfig(); err != nil {
			if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
				ErrLoad = fmt.Errorf("could not read configuration file: %w", err)
				return
			}
		}

		nasDomain := viper.GetString(KeyNASFQDN)
		viper.SetDefault(KeyNASFQDN, "localhost")

		viper.SetDefault(KeyParakeetModel, "")

		viper.SetDefault(KeyPlexAPIURL, "https://localhost:32400")
		viper.SetDefault(KeyPlexAPIToken, "")

		viper.SetDefault(KeySCPChownGID, 1000)
		viper.SetDefault(KeySCPChownGroup, "media")
		viper.SetDefault(KeySCPChownUID, 1000)
		viper.SetDefault(KeySCPChownUser, "media")

		viper.SetDefault(KeySCPDestAnimesPaths, []string{})
		viper.SetDefault(KeySCPDestMoviesPaths, []string{})
		viper.SetDefault(KeySCPDestTVShowsPaths, []string{})

		sshHost := viper.GetString(KeySSHHost)
		viper.SetDefault(KeySSHHost, "localhost")
		if nasDomain != "" && sshHost == "" {
			viper.Set(KeySSHHost, nasDomain)
		}

		homedir, _ := os.UserHomeDir()
		sep := string(filepath.Separator)
		tildeStr := fmt.Sprintf("~%s", sep)

		sshKnownHosts := viper.GetString(KeySSHClientKnownHosts)
		if sshKnownHosts != "" && strings.HasPrefix(sshKnownHosts, tildeStr) {
			sshKnownHosts = strings.Replace(sshKnownHosts, tildeStr, homedir+sep, 1)
			viper.Set(KeySSHClientKnownHosts, sshKnownHosts)
		} else {
			defaultKnownHosts := filepath.Join(homedir, ".ssh", "known_hosts")
			viper.SetDefault(KeySSHClientKnownHosts, defaultKnownHosts)
		}

		sshPrivateKey := viper.GetString(KeySSHClientPrivateKey)
		if sshPrivateKey != "" && strings.HasPrefix(sshPrivateKey, tildeStr) {
			sshPrivateKey = strings.Replace(sshPrivateKey, tildeStr, homedir+sep, 1)
			viper.Set(KeySSHClientPrivateKey, sshPrivateKey)
		} else {
			defaultPrivateKey := filepath.Join(homedir, ".ssh", "id_rsa")
			viper.SetDefault(KeySSHClientPrivateKey, defaultPrivateKey)
		}

		viper.SetDefault(KeySSHPort, "22")

		currentUser, _ := user.Current()
		var defaultUsername string
		if currentUser != nil {
			defaultUsername = currentUser.Username
		} else {
			defaultUsername = os.Getenv("USER")
		}
		viper.SetDefault(KeySSHUser, defaultUsername)

		viper.SetDefault(KeyTermRefreshInterval, time.Second)

		viper.SetDefault(KeyTMDBAPIKey, "")
	})
}

type (
	Config struct {
		NAS      NAS      `yaml:"nas"`
		Parakeet Parakeet `yaml:"parakeet"`
		Plex     Plex     `yaml:"plex"`
		SCP      SCP      `yaml:"scp"`
		SSH      SSH      `yaml:"ssh"`
		Term     Term     `yaml:"term"`
		TMDB     TMDB     `yaml:"tmdb"`
	}
	NAS struct {
		FQDN string `yaml:"fqdn"`
	}
	Parakeet struct {
		Model string `yaml:"model"`
	}
	Plex struct {
		API PlexAPI `yaml:"api"`
	}
	PlexAPI struct {
		URL   string `yaml:"url"`
		Token string `yaml:"token"`
	}
	SCP struct {
		Chown SCPChown `yaml:"chown"`
		Dest  SCPDest  `yaml:"dest"`
	}
	SCPChown struct {
		UID   int    `yaml:"uid"`
		User  string `yaml:"user"`
		GID   int    `yaml:"gid"`
		Group string `yaml:"group"`
	}
	SCPDest struct {
		AnimesPaths  []string `yaml:"animespaths"`
		MoviesPaths  []string `yaml:"moviespaths"`
		TVShowsPaths []string `yaml:"tvshowspaths"`
	}
	SSH struct {
		Host   string    `yaml:"host"`
		Port   int       `yaml:"port"`
		User   string    `yaml:"user"`
		Client SSHClient `yaml:"client"`
	}
	SSHClient struct {
		KnownHosts string `yaml:"knownhosts"`
		PrivateKey string `yaml:"privatekey"`
	}
	Term struct {
		RefreshInterval time.Duration `yaml:"refreshinterval"`
	}
	TMDB struct {
		API TMDBAPI `yaml:"api"`
	}
	TMDBAPI struct {
		Key string `yaml:"key"`
	}
)

func Save() error {
	cfg := Config{
		NAS: NAS{
			FQDN: viper.GetString(KeyNASFQDN),
		},
		Parakeet: Parakeet{
			Model: viper.GetString(KeyParakeetModel),
		},
		Plex: Plex{
			API: PlexAPI{
				URL:   viper.GetString(KeyPlexAPIURL),
				Token: viper.GetString(KeyPlexAPIToken),
			},
		},
		SCP: SCP{
			Chown: SCPChown{
				UID:   viper.GetInt(KeySCPChownUID),
				User:  viper.GetString(KeySCPChownUser),
				GID:   viper.GetInt(KeySCPChownGID),
				Group: viper.GetString(KeySCPChownGroup),
			},
			Dest: SCPDest{
				AnimesPaths:  viper.GetStringSlice(KeySCPDestAnimesPaths),
				MoviesPaths:  viper.GetStringSlice(KeySCPDestMoviesPaths),
				TVShowsPaths: viper.GetStringSlice(KeySCPDestTVShowsPaths),
			},
		},
		SSH: SSH{
			Host: viper.GetString(KeySSHHost),
			Port: viper.GetInt(KeySSHPort),
			User: viper.GetString(KeySSHUser),
			Client: SSHClient{
				KnownHosts: viper.GetString(KeySSHClientKnownHosts),
				PrivateKey: viper.GetString(KeySSHClientPrivateKey),
			},
		},
		Term: Term{
			RefreshInterval: viper.GetDuration(KeyTermRefreshInterval),
		},
		TMDB: TMDB{
			API: TMDBAPI{
				Key: viper.GetString(KeyTMDBAPIKey),
			},
		},
	}

	// The file holds API tokens, so it is only readable by its owner.
	file, err := os.OpenFile(filepath.Join(Dir, Filename), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, SecretFileMode)
	if err != nil {
		return fmt.Errorf("could not open file for write: %w", err)
	}
	defer func() { _ = file.Close() }()

	if err := file.Chmod(SecretFileMode); err != nil {
		return fmt.Errorf("could not restrict configuration permissions: %w", err)
	}

	yamlEncoder := yaml.NewEncoder(file)
	yamlEncoder.SetIndent(2)

	if err := yamlEncoder.Encode(cfg); err != nil {
		return fmt.Errorf("could not write configuration: %w", err)
	}
	if err := yamlEncoder.Close(); err != nil {
		return fmt.Errorf("could not write configuration: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("could not save configuration: %w", err)
	}

	return nil
}
