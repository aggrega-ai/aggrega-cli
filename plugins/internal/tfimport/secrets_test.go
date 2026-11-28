// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
)

// flexibleServer is an Azure Database for PostgreSQL flexible server named
// name, reading its administrator's password from the expression given.
func flexibleServer(name, password string) string {
	return "resource \"azurerm_postgresql_flexible_server\" \"" + name + "\" {\n  name                   = \"" + name +
		"\"\n  resource_group_name    = \"rg\"\n  location               = \"westeurope\"\n" +
		"  administrator_login    = \"app\"\n  administrator_password = " + password + "\n}\n\n"
}

// TestRandomPasswordIntoASlot reads a random_password two flexible servers
// read as their administrator's password, and a random_string a MySQL
// flexible server reads so: neither is an instance of its own; the first
// server's password slot takes core/random-password, its length and whether
// it holds special characters read from the random_password, and the second
// server's the kit's referenced secret naming the first's; the MySQL server's
// root password slot takes core/random-password from the random_string.
func TestRandomPasswordIntoASlot(t *testing.T) {
	g := related(t, filesOf("main.tf", "resource \"random_password\" \"pg\" {\n  length  = 24\n  special = false\n}\n\n"+
		"resource \"random_string\" \"my\" {\n  length = 16\n}\n\n"+
		flexibleServer("a", "random_password.pg.result")+flexibleServer("b", "random_password.pg.result")+
		"resource \"azurerm_mysql_flexible_server\" \"m\" {\n  name                   = \"m\"\n"+
		"  resource_group_name    = \"rg\"\n  location               = \"westeurope\"\n"+
		"  administrator_login    = \"app\"\n  administrator_password = random_string.my.result\n}\n"))
	by, _ := classified(t, inputOf(t, ""), testFormat(), g)
	pg := by["random_password.pg"]
	if pg.Class != cloudimport.ClassAttached || len(pg.Attach) != 2 {
		t.Fatalf("the random_password is classed %s with the attachments %+v, want attached on both servers",
			pg.Class, pg.Attach)
	}
	first, second := pg.Attach[0], pg.Attach[1]
	if first.Into != "azurerm_postgresql_flexible_server.a" || first.Slot != "password" ||
		first.Feature != "core/random-password" || !reflect.DeepEqual(first.Values, randomValues) {
		t.Errorf("the first attachment is %+v, want core/random-password at a's password slot, its length and "+
			"symbols read from the random_password", first)
	}
	if second.Into != "azurerm_postgresql_flexible_server.b" || second.Slot != "password" ||
		second.Feature != "core/referenced-secret" || second.Secret == nil || !second.Secret.Referenced ||
		second.Secret.Origin == "" {
		t.Errorf("the second attachment is %+v, want the kit's referenced secret at b's password slot, naming the "+
			"first's", second)
	}
	my := by["random_string.my"]
	if my.Class != cloudimport.ClassAttached || len(my.Attach) != 1 || my.Attach[0].Slot != "root_password" ||
		my.Attach[0].Feature != "core/random-password" {
		t.Errorf("the random_string is classed %s with %+v, want core/random-password at the MySQL server's "+
			"root password slot", my.Class, my.Attach)
	}
}

// TestSecretStoreReadPerCloud reads a secret of each cloud's secret store at
// a credential slot — a data source of an AWS Secrets Manager secret's
// version a RabbitMQ broker reads, a data source of an Azure Key Vault secret a
// flexible server reads, and a Google Secret Manager secret an AlloyDB cluster
// reads, which the configuration creates — each attached as the kit's
// referenced secret, its origin the name or ID the configuration writes, and
// realized by no FeatureRecipe, as the hub holds none for such a secret.
func TestSecretStoreReadPerCloud(t *testing.T) {
	g := related(t, filesOf("main.tf", `data "aws_secretsmanager_secret_version" "mq" {
  secret_id = "prod/mq"
}

resource "aws_mq_broker" "mq" {
  broker_name        = "mq"
  engine_type        = "RabbitMQ"
  engine_version     = "3.13"
  host_instance_type = "mq.m5.large"

  user {
    username = "app"
    password = data.aws_secretsmanager_secret_version.mq.secret_string
  }
}

data "azurerm_key_vault_secret" "pg" {
  name         = "pg-password"
  key_vault_id = "kv-id"
}

`+flexibleServer("pg", "data.azurerm_key_vault_secret.pg.value")+`resource "google_secret_manager_secret" "db" {
  secret_id = "alloy-password"
}

resource "google_alloydb_cluster" "db" {
  cluster_id = "db"
  location   = "europe-west1"

  initial_user {
    user     = "postgres"
    password = google_secret_manager_secret.db.id
  }
}
`))
	by, _ := classified(t, inputOf(t, ""), testFormat(), g)
	for _, c := range []struct{ id, into, origin string }{
		{"data.aws_secretsmanager_secret_version.mq", "aws_mq_broker.mq", "prod/mq"},
		{"data.azurerm_key_vault_secret.pg", "azurerm_postgresql_flexible_server.pg", "pg-password"},
		{"google_secret_manager_secret.db", "google_alloydb_cluster.db", "alloy-password"},
	} {
		cl := by[c.id]
		if cl.Class != cloudimport.ClassAttached || len(cl.Attach) != 1 {
			t.Errorf("%s is classed %s with %+v, want attached on %s", c.id, cl.Class, cl.Attach, c.into)
			continue
		}
		a := cl.Attach[0]
		if a.Into != c.into || a.Slot != "password" || a.Feature != "core/referenced-secret" || a.Secret == nil ||
			!a.Secret.Referenced || a.Secret.Origin != c.origin || a.Secret.Realization != "" ||
			a.Secret.Form(formatName).Realization != "" {
			t.Errorf("%s is attached as %+v, want the kit's referenced secret at %s's password slot, its origin %s, "+
				"realized by no FeatureRecipe", c.id, a, c.into, c.origin)
		}
	}
}

// realizationsWarned returns the warnings of diags saying a secret is realized
// otherwise than the Manifest maps its type.
func realizationsWarned(diags []aggrega.Diagnostic) []aggrega.Diagnostic {
	var out []aggrega.Diagnostic
	for _, d := range diags {
		if d.Code == string(cloudimport.CodeValueNotCarried) && strings.Contains(d.Message, "the drafted Manifest maps") {
			out = append(out, d)
		}
	}
	return out
}

// TestMixedCloudSecretsReported reads an Azure Key Vault secret and a Google
// Secret Manager secret, each read by a database of its own cloud: where the
// attach rules name a realization for each, the Manifest maps the referenced
// secret to the first's, and the second, realized otherwise, is warned
// value-not-carried naming its realization and the first's; where they name
// none, nothing is warned.
func TestMixedCloudSecretsReported(t *testing.T) {
	files := filesOf("main.tf", `data "azurerm_key_vault_secret" "pg" {
  name         = "pg-password"
  key_vault_id = "kv-id"
}

`+flexibleServer("pg", "data.azurerm_key_vault_secret.pg.value")+`data "google_secret_manager_secret_version" "db" {
  secret = "alloy-password"
}

resource "google_alloydb_cluster" "db" {
  cluster_id = "db"
  location   = "europe-west1"

  initial_user {
    user     = "postgres"
    password = data.google_secret_manager_secret_version.db.secret_data
  }
}
`)
	release := func(rules []cloudimport.AttachRule) []aggrega.Diagnostic {
		g := related(t, files)
		in, f := inputOf(t, ""), testFormat(rules...)
		_, cls := classified(t, in, f, g)
		aggregate, _ := cloudimport.Aggregate(in, f, g, cls)
		_, diags := cloudimport.Release(in, f, g, cls, aggregate)
		return diags
	}
	named := slices.Clone(attachRules)
	for i := range named {
		switch {
		case strings.HasPrefix(named[i].Type, "azurerm_key_vault_secret"):
			named[i].Realization = "terraform/key-vault-secret"
		case strings.HasPrefix(named[i].Type, "google_secret_manager_secret"):
			named[i].Realization = "terraform/google-secret-manager-secret"
		}
	}
	warned := realizationsWarned(release(named))
	if len(warned) != 1 || !strings.Contains(warned[0].Message, "terraform/key-vault-secret") ||
		!strings.Contains(warned[0].Message, "terraform/google-secret-manager-secret") {
		t.Errorf("with a realization named for each cloud, the warnings are %+v, want one naming both", warned)
	}
	if warned := realizationsWarned(release(nil)); len(warned) != 0 {
		t.Errorf("with no realization named, the warnings are %+v, want none", warned)
	}
}

// TestRandomPasswordReadOnlyAtAGeneratedMasterPasswordIsNotCarried reads a
// random_password an RDS instance of PostgreSQL reads as its master password,
// which the RDS Recipe has the service generate: the random_password is no
// node of the graph, reported resource-not-carried naming the Recipe, and a
// line of the Aggregate's opening comment names it; the instance's master
// password is no property of its body, kept in its body as written, and the
// instance says the password is never attached; an Aurora cluster's
// write-only master password is read so too. Where the instance stays
// unmapped — its engine no row maps, a mapping_overrides entry mapping it to
// another Component, or the source reading it and not creating it — or where
// a flexible server reads the random_password at its password slot too, the
// random_password is kept.
func TestRandomPasswordReadOnlyAtAGeneratedMasterPasswordIsNotCarried(t *testing.T) {
	configOf := func(engine, more string) []file {
		return filesOf("main.tf", "resource \"random_password\" \"db\" {\n  length = 20\n}\n\n"+
			"resource \"aws_db_instance\" \"main\" {\n  identifier        = \"main\"\n  engine            = \""+engine+
			"\"\n  engine_version    = \"16\"\n  instance_class    = \"db.t3.micro\"\n  allocated_storage = 20\n"+
			"  username          = \"app\"\n  password          = random_password.db.result\n}\n\n"+more)
	}
	g := related(t, configOf("postgres", ""))
	diags := generatedPasswords(inputOf(t, ""), g, Table())
	naming(t, diags, cloudimport.CodeResourceNotCarried, "random_password.db", "postgres-rds")
	if slices.Contains(ids(g), "random_password.db") {
		t.Errorf("nodes = %q, want the random_password left out", ids(g))
	}
	if !slices.ContainsFunc(g.Notes, func(n string) bool {
		return strings.Contains(n, "random_password.db") && strings.Contains(n, "postgres-rds")
	}) {
		t.Errorf("notes = %q, want a line naming the random_password and the Recipe", g.Notes)
	}
	db := nodeOf(t, g, "aws_db_instance.main")
	if propAt(db.Body, propPath("password")) != nil || propAt(db.AsWritten, propPath("password")) == nil {
		t.Errorf("the instance's body writes %+v and its body as written %+v, want the password in the second "+
			"alone", db.Body, db.AsWritten)
	}
	if !slices.ContainsFunc(db.SaysIfMapped, func(s string) bool { return strings.Contains(s, "never attached") }) {
		t.Errorf("the instance says %q, want its master password never attached", db.SaysIfMapped)
	}

	writeOnly := related(t, filesOf("main.tf", "resource \"random_password\" \"db\" {\n  length = 20\n}\n\n"+
		"resource \"aws_rds_cluster\" \"orders\" {\n  cluster_identifier = \"orders\"\n"+
		"  engine             = \"aurora-postgresql\"\n  master_password_wo = random_password.db.result\n}\n"))
	naming(t, generatedPasswords(inputOf(t, ""), writeOnly, Table()), cloudimport.CodeResourceNotCarried,
		"random_password.db", "postgres-aurora")
	if cluster := nodeOf(t, writeOnly, "aws_rds_cluster.orders"); propAt(cluster.Body, propPath("master_password_wo")) != nil {
		t.Errorf("the cluster's body writes %+v, want the write-only master password left out", cluster.Body)
	}

	for _, c := range []struct {
		name     string
		files    []file
		settings string
		existing bool
	}{
		{"an engine no row maps", configOf("oracle-ee", ""), "", false},
		{"a mapping_overrides entry", configOf("postgres", ""), `{"mapping_overrides": {"terraform": {"aws_db_instance": ` +
			`{"component": "core/datastore/mysql", "category": "datastore"}}}}`, false},
		{"an instance the source reads", configOf("postgres", ""), "", true},
		{"another credential slot", configOf("postgres", flexibleServer("pg", "random_password.db.result")), "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := related(t, c.files)
			if c.existing {
				nodeOf(t, g, "aws_db_instance.main").Existing = true
			}
			in := inputOf(t, c.settings)
			if diags := generatedPasswords(in, g, Table()); len(diags) != 0 {
				t.Fatalf("diagnostics = %+v, want the random_password kept", diags)
			}
			nodeOf(t, g, "random_password.db")
			if c.name != "another credential slot" {
				return
			}
			by, _ := classified(t, in, testFormat(), g)
			if cl := by["random_password.db"]; cl.Class != cloudimport.ClassAttached ||
				!slices.ContainsFunc(cl.Attach, func(a cloudimport.Attachment) bool {
					return a.Into == "azurerm_postgresql_flexible_server.pg" && a.Feature == "core/random-password"
				}) {
				t.Errorf("the random_password is classed %s with %+v, want core/random-password on the flexible "+
					"server", cl.Class, cl.Attach)
			}
		})
	}
}

// TestSensitiveLocalModuleOutputIsACredential reads a local module's output
// marked sensitive, reading a resource's attribute whole, as a credential read
// from that resource, and one not marked sensitive as a reference.
func TestSensitiveLocalModuleOutputIsACredential(t *testing.T) {
	g, diags := graphOf(t, filesOf(
		"main.tf", "module \"db\" {\n  source = \"./db\"\n}\n\nresource \"aws_sns_topic\" \"t\" {\n"+
			"  name         = module.db.password\n  display_name = module.db.address\n}\n",
		"db/main.tf", "resource \"aws_db_instance\" \"this\" {\n  engine = \"postgres\"\n}\n\n"+
			"output \"password\" {\n  value     = aws_db_instance.this.password\n  sensitive = true\n}\n\n"+
			"output \"address\" {\n  value = aws_db_instance.this.address\n}\n",
	), ".")
	noDiagnostics(t, diags)
	topic := nodeOf(t, g, "aws_sns_topic.t")
	if got, want := propValue(t, topic, "name"), (cloudimport.Credential{Node: "module.db.aws_db_instance.this",
		What: "password"}); !reflect.DeepEqual(got, want) {
		t.Errorf("the sensitive output reads %#v, want %#v", got, want)
	}
	if got, want := propValue(t, topic, "display_name"), (cloudimport.Ref{Node: "module.db.aws_db_instance.this",
		Attr: []string{"address"}}); !reflect.DeepEqual(got, want) {
		t.Errorf("the output reads %#v, want %#v", got, want)
	}
}
