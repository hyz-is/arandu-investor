package feature_test

import (
	"testing"

	"github.com/arandu-io/hesape/database/migrations"
)

// Two modules over the same configuration declare the same migrations: the
// registry an application's boot fills accepts the second -- a test suite
// boots one application per test -- and refuses only a name declared for
// another migration.
func TestTwoModulesDeclareTheSameMigrations(t *testing.T) {
	t.Parallel()
	group := "investor-registry-" + t.Name()
	for _, w := range []world{install(t), install(t)} {
		for _, m := range w.module.Migrations() {
			migrations.Register(m, group)
		}
	}
}
