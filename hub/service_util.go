package main

import (
	"time"

	"github.com/jackc/pgx/v5"
)

var pgxNoRows = pgx.ErrNoRows

func timeNowRFC3339() string { return time.Now().UTC().Format(time.RFC3339) }
