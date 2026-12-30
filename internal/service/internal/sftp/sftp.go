package sftp

import (
	"errors"

	"github.com/pkg/sftp"

	sshsvc "github.com/jeremiergz/nas-cli/internal/service/internal/ssh"
)

type Service struct {
	Client *sftp.Client
	ssh    *sshsvc.Service
}

func New() *Service {
	return &Service{}
}

// Connect opens the SSH and SFTP connections. It does nothing when already connected.
func (s *Service) Connect() error {
	if s.Client != nil {
		return nil
	}

	sshSvc := sshsvc.New()

	err := sshSvc.Connect()
	if err != nil {
		return err
	}

	sftpClient, err := sftp.NewClient(
		sshSvc.Client,
		sftp.UseConcurrentReads(true),
		sftp.UseConcurrentWrites(true),
		sftp.MaxConcurrentRequestsPerFile(256),
		sftp.MaxPacketUnchecked(128*1024),
	)

	if err != nil {
		_ = sshSvc.Disconnect()
		return err
	}

	s.Client = sftpClient
	s.ssh = sshSvc

	return nil
}

func (s *Service) Disconnect() error {
	var err error
	if s.Client != nil {
		err = s.Client.Close()
		s.Client = nil
	}
	if s.ssh != nil {
		err = errors.Join(err, s.ssh.Disconnect())
		s.ssh = nil
	}
	return err
}

func (s *Service) SendCommands(cmds ...string) ([]byte, error) {
	if s.ssh == nil {
		return nil, errors.New("not connected to SFTP server")
	}
	return s.ssh.SendCommands(cmds...)
}
