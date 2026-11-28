# Terraform reader fixtures

Every file here is synthetic, written for the reader's tests; none is copied from a provider's documentation or a
published module.

- `same/native/main.tf`, `same/json/main.tf.json` — one configuration written in the native syntax and in JSON: a
  `terraform` block with its required providers, a provider, two variables (one defaulting to a list), locals, a
  security group writing two `ingress` blocks, one `egress` block, a map of tags (one key quoted), lists of addresses
  and two `dynamic` blocks labelled `ingress` and `egress`, a data source, a module call and an output, each in the
  same order in both files.
- `order/a.tf.json`, `order/b.tf` — locals and an output in JSON, and a variable, a queue and another variable in the
  native syntax, so that files read in name order and blocks in the order each file writes them, not grouped by
  kind.
- `notread/native/main.tf` — a queue beside the blocks the reader does not read: an S3 `backend` inside the
  `terraform` block, `moved`, `import`, `removed`, a `check`, and an `ephemeral` resource, a kind the reader does not
  know.
- `notread/json/main.tf.json` — a queue beside a `cloud` block inside the `terraform` block, a list of `moved` blocks
  and an `ephemeral` resource, in JSON.
- `broken/main.tf` — a queue whose `visibility_timeout_seconds` has no value, so the file does not parse at line 3,
  column 31.
- `override/` — a queue in `main.tf` and the same queue renamed in the override file `main_override.tf`.
- `brokencall/` — a root module calling `./modules/queue` whose `name` argument has no value, so its one file does not
  parse at line 3, beside the module it calls.
- `layout/` — `envs/prod/` and `envs/dev/`, each calling `../../modules/db`, which declares a variable and a
  database instance.
- `single/` — a root module calling `./modules/queue`, beside a `terraform.tfvars`.
- `varsonly/` — a `terraform.tfvars` and a `prod.tfvars`, and no configuration file.
- `initialised/` — a root module calling a registry module and declaring a queue, as `terraform init` leaves it: a
  `.terraform.lock.hcl`, the installed modules' record `.terraform/modules/modules.json`, the installed module's
  files under `.terraform/modules/db/`, declaring a database instance and a parameter group, and a text file standing
  for a provider binary under `.terraform/providers/`.
- `cdktf/main.tf.json` — a configuration as CDK for Terraform writes it, with `"//"` comment members where Terraform
  reads them as comments: at the top level, in the body of each block, in a nested block and in each block of a list
  of nested blocks.

## Lowering, variables and variable files (`lower/`)

Each directory holds one form an expression or a variable is written in, read as the root module.

- `lower/literal/` — outputs writing literal text, an integer and a decimal past a float's precision, a negative
  number, a sum of literals, a boolean, null, a list and an object.
- `lower/variable/` — a string variable and an object variable, read whole and by one attribute.
- `lower/local/` — local values composing text from a variable, reading one another, building an object, two
  reading each other in a cycle, one calling a function read by an attribute, and an output reading a local value no
  block declares.
- `lower/budget/` — local values each composing the one before twice, read at a depth within the lowering's bound
  and at one past it.
- `lower/template/native/`, `lower/template/json/` — a template interpolating a variable, a heredoc, and a template
  interpolating a number, in either syntax.
- `lower/directive/` — templates holding an if and a for directive.
- `lower/reference/` — a database instance and outputs reading its attribute, composing it into text, reading a tag
  by its key, and reading the resource whole.
- `lower/index/` — queues repeated by for_each and by count, outputs reading one instance by key and by index, and a
  queue reading its sibling's instance by `count.index` inside `jsonencode`.
- `lower/splat/` — an instance repeated by count read through a splat and through an attribute splat.
- `lower/module/` — a registry module call and a local module call, outputs reading an output of each, an attribute
  of a local module's output, and the registry module whole.
- `lower/data/` — a data source read by an attribute and by an attribute of an item of a list it holds.
- `lower/jsonencode/native/`, `lower/jsonencode/json/` — a task definition's container definitions and a policy
  written through `jsonencode`, holding a variable, empty objects and empty lists, in either syntax.
- `lower/repetition/` — queues repeated by count and by for_each over a map of objects, reading `count.index`,
  `each.key` and `each.value`.
- `lower/deploytime/` — outputs Terraform evaluates when it applies the configuration: the workspace, calls over
  literals and over a variable, a conditional, a for expression, a path, an operation and another attribute of
  `terraform`.
- `lower/numbers/native/`, `lower/numbers/json/` — numbers whose exponent is far past a float's range, written as
  literals, computed, interpolated into text and compared as text, and a decimal with a trailing zero, in either
  syntax.
- `lower/escapes/native/`, `lower/escapes/json/` — text written with `$${`, `%%{` and a Go template's `{{ }}`, in
  either syntax.
- `lower/body/` — a security group writing every meta-argument but `for_each`, two blocks of one type, one block of
  another holding a dynamic block, an empty block, a map, lists, and a dynamic block of its own; a second security
  group writing `for_each`.
- `lower/params/native/`, `lower/params/json/` — variables of every type, with literal defaults, a description, a
  sensitive variable, one declaring `nullable = false` and a validation block, a default written as a call, a
  default of null, a default and a description written with `$${`, and a `sensitive` and a default written as an
  operation converting text to a number far past a float's range; the JSON file writes its types as text, a
  number default with a trailing zero, and text that would read as a template.
- `lower/varfiles/order/` — `terraform.tfvars`, `terraform.tfvars.json`, `a.auto.tfvars.json`, `b.auto.tfvars` and
  `prod.tfvars`, each setting a value a later file sets again.
- `lower/varfiles/several/` — a `terraform.tfvars` beside `dev.tfvars` and `prod.tfvars`, and a `terraform.tfvars`
  of another directory.
- `lower/varfiles/undeclared/` — a `terraform.tfvars` setting a variable the root module does not declare.
- `lower/varfiles/broken/` — a `terraform.tfvars` whose one value is missing, so it does not parse.
- `lower/varfiles/null/` — a `terraform.tfvars` setting two variables, one declared `nullable = false`, and a later
  `z.auto.tfvars` setting both to null.
- `lower/varfiles/expression/` — a `terraform.tfvars` giving a variable a reference to another, which is no literal.
- `lower/varfiles/quoted/` — the same reference written as quoted text.
- `lower/varfiles/number/` — a `terraform.tfvars` interpolating a number far past a float's range into text.
- `lower/varfiles/computed/` — a `terraform.tfvars` giving variables a conversion of text to a number inside a
  product, a sum, a number far past a float's range, a list holding one, and a plain number.
- `lower/varfiles/computedjson/` — a `terraform.tfvars.json` giving variables a number far past a float's range, a
  list holding one, and a plain number.

## Module calls (`modules/`)

Each directory is one import, read with its root module in the imported directory unless it says otherwise.

- `modules/layout/` — `envs/prod/` and `envs/dev/`, each calling `../../modules/db`, which declares a variable, a
  registry module call by a version range and a database instance; `envs/prod/` holds the record of the installed
  modules, opening with the root module's own record, then the local call's and the nested registry call's, whose
  source is qualified by its registry's host. Its root module is `envs/prod`.
- `modules/bind/` — a root module calling `./modules/db` with one argument composed from a variable; the module
  declares a variable the call sets, one taking its default, one with no default the call does not set, a database
  instance reading all three, and two outputs, which a queue and an output of the root module read.
- `modules/nested/` — a root module calling `./modules/app`, which calls `../db`, passing the root's argument
  through; the root's output reads the nested module's output through the outer one, and the root module and the
  nested module each read a data source.
- `modules/depends/` — a role, a local module call depending on it, and a queue depending on the call; the module
  declares a parameter group and a database instance depending on it.
- `modules/cycle/` — a root module calling `./modules/a`, which calls `../b`, which calls `../a` again.
- `modules/outside/` — a root module calling `../shared`, outside the imported directory, and a queue reading one of
  its outputs.
- `modules/registry/` — a registry module call written with the registry's host, a namespace read under another,
  a subdirectory, an exact version, providers and a dependency on a resource beside it.
- `modules/sources/` — module calls of a git repository, a GitHub repository, an OCI registry, a private registry
  stating an exact version, an archive and an object-storage bucket.
- `modules/versions/` — registry module calls by an exact version, by `=` and an exact version, and by three
  ranges; every call but the last has an entry in the record of the installed modules, the first two ranges' entries
  one under each public registry's host.
- `modules/stale/` — a registry module call whose entry in the record of the installed modules names another
  module, as `terraform init` leaves it before the call changed.
- `modules/skipped/` — a queue and a `moved` block beside the override files `override.tf` and
  `db_override.tf.json` and a text file standing for a provider binary under `.terraform/providers/`.

## Imports end to end (`golden/`)

Each directory holds one import: `source/` the files a directory import hands, `want/` the files it writes, its
diagnostics and its decisions.

- `golden/aws/` — the rds module and a lambda module whose environment reads the database's address, a raw RDS
  instance writing its password from a sensitive variable, an Amazon ECS service whose task definition's container
  definitions read that instance's address and a variable, behind a target group, a VPC and the service's cluster, a
  data source of subnets looked up by a filter, a variable validated by a validation block, a `terraform.tfvars`
  beside a `dev.tfvars` and a `prod.tfvars`, and a lock file.
- `golden/azure/` — a flexible server and the database it hosts, a container app reading the server's FQDN behind
  ingress, an Azure Verified Module the table maps, a resource group and a container app environment.
- `golden/google/` — a Cloud Run service reading the private address of the GoogleCloudPlatform Cloud SQL module,
  the provider's project and region, a raw Cloud SQL instance with its database and a user writing a password, and
  a lock file holding an OpenTofu entry.
- `golden/fromsource/` — an AppSync API reading a parameter's value at a top-level argument and a user pool's ID
  inside one `user_pool_config` block and inside the second of two `additional_authentication_provider` blocks, the
  user pool, the parameter, an IP set writing a list of addresses, and a lock file.
- `golden/wrapped/` — a public registry module called by a version range, which the record of the installed modules
  resolves, and a private registry module, neither of which a row maps, each read by a function's environment, and an
  Azure Verified Module no row maps setting its telemetry.
- `golden/repetition/` — queues repeated by a count, by a for_each over a set and by a count of one instance or none
  under a boolean variable, and a local module call repeated by a for_each.
- `golden/randompassword/` — a random password a flexible server reads as its administrator password.
- `golden/aliasedprovider/` — Cloud Run services selecting two aliases of the Google provider, one writing the
  project and the region and one the region and credentials, a Bigtable instance selecting the google-beta provider,
  a queue selecting an AWS alias, and a lock file.
- `golden/mixedclouds/` — a PostgreSQL instance on AWS and one on Google Cloud with its database.
