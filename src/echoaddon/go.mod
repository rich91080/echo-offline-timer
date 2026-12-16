module projectecho/echoaddon

go 1.27.0

require github.com/HuskerMinion/techo5/echod v0.0.0

// Host-only build prerequisite: the release-tagged v1.6.76 checkout is ignored by Git.
replace github.com/HuskerMinion/techo5/echod => ../../.tools/techo5-v1.6.76/echod
