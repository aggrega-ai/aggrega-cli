# Root configuration for this boundary. Each component rendered here is one
# module block below, and the directory that block points at holds that
# component's own files. One configuration means one dependency graph, which is
# what lets a reference or a depends_on reach from one component to another.

module "network" {
  source = "./modules/network"
}

module "store" {
  source = "./modules/store"
}
