load("@aspect_rules_ts//ts:defs.bzl", "ts_project")

package(default_visibility = ["//ts:__subpackages__"])

ts_project(
    name = "markup",
    srcs = ["markup.ts"],
    declaration = True,
    source_map = True,
    transpiler = "tsc",
    tsconfig = "//ts:tsconfig_bin",
)
