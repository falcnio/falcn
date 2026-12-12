// Command migrate applies ops/postgres/NNN_*.sql in order to the database
// named by -dsn or LOCHIN_DATABASE_URL, idempotently, recording a checksum
// per migration and refusing checksum drift (see services/migrate). It
// never drops databases or tables and never resets volumes. With -dry-run
// it lists the ordered migrations and checksums without contacting a
// database.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	_ "github.com/lib/pq"

	"github.com/lochin-app/lochin/services/migrate"
)

var errUsage = errors.New("usage error")

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if errors.Is(err, errUsage) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("migrate", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dir := flags.String("dir", "ops/postgres", "migration directory (NNN_name.sql files)")
	dsnFlag := flags.String("dsn", "", "PostgreSQL DSN (default LOCHIN_DATABASE_URL)")
	dryRun := flags.Bool("dry-run", false, "list migrations and checksums without contacting a database")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("%w: unexpected arguments %v", errUsage, flags.Args())
	}
	migrations, err := migrate.Discover(*dir)
	if err != nil {
		return err
	}
	if *dryRun {
		for _, migration := range migrations {
			fmt.Fprintf(stdout, "%s\t%s\t%s\n", migration.Version, migration.Checksum, migration.Path)
		}
		return nil
	}
	dsn := *dsnFlag
	if dsn == "" {
		dsn = os.Getenv("LOCHIN_DATABASE_URL")
	}
	if dsn == "" {
		return fmt.Errorf("%w: database DSN required: set LOCHIN_DATABASE_URL or -dsn (or use -dry-run)", errUsage)
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	plan, err := migrate.Apply(ctx, db, migrations)
	if err != nil {
		return err
	}
	for _, planned := range plan {
		fmt.Fprintf(stdout, "%s %s checksum=%s\n", planned.Action, planned.Migration.Version, planned.Migration.Checksum)
	}
	return nil
}
