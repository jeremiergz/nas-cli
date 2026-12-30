package service

import (
	"github.com/jeremiergz/nas-cli/internal/service/internal/sftp"
)

// SFTP is the connection to the NAS, shared by all commands.
var SFTP = sftp.New()
