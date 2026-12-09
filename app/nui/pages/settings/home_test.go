package settings_test

import (
	"os"
	"testing"

	"paddock/internal/config/hometest"
)

func TestMain(m *testing.M) { os.Exit(hometest.Run(m)) }
