load("@rules_cc//cc:cc_library.bzl", "cc_library")
load("@rules_cc//cc:cc_test.bzl", "cc_test")

package(default_visibility = ["//visibility:private"])

cc_library(
    name = "lexer",
    srcs = ["arrow_lexer.cc"],
    hdrs = [
        "arrow_lexer.h",
        "arrow_token.h",
    ],
    deps = [
        "@abseil-cpp//absl/log",
        "@abseil-cpp//absl/strings",
    ],
)

cc_library(
    name = "parser",
    srcs = ["arrow_parser.cc"],
    hdrs = ["arrow_parser.h"],
    deps = [
        ":lexer",
        "@abseil-cpp//absl/functional:function_ref",
        "@abseil-cpp//absl/log",
        "@abseil-cpp//absl/status",
        "@abseil-cpp//absl/strings",
    ],
)

cc_test(
    name = "parser_test",
    size = "small",
    srcs = ["parser_test.cc"],
    deps = [
        ":lexer",
        ":parser",
        "//cpp/markup",
        "@googletest//:gtest_main",
    ],
)
