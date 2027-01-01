#include "arrow_parser.h"

#include <cstdint>
#include <map>
#include <string>
#include <vector>

#include "absl/strings/string_view.h"
#include "cpp/markup/markup.h"
#include "gmock/gmock.h"
#include "gtest/gtest.h"

namespace arrow {
namespace {

struct ParserTestCase {
  NodeType nt;
  std::vector<absl::string_view> inputs;
};

TEST(ParserTest, NodeTypes) {
  const ParserTestCase tests[] = {
      {NodeType::Arrow,
       {
           "«() => a»",
           "(«(a) => b»), (c)",
           "«(a, b = «(c) => d») => «(e) => f»»",
           "«(a = «(b = «(c = d) => e») => f») => g»",
           "(«(a = (b), c = «() => (d)») => e»)",
       }},
      {NodeType::Paren,
       {
           "«(a)», () => «(b)»",
           "«(«(«(a)»)»)»",
           "(a = «(b)», c = () => «(d)») => «(e)»",
           "«((a = «(b)») => «(c)»)»",
       }},
      {NodeType::Param,
       {
           "(«a», «b = (c)») => d",
           "(«a = («b = («c») => d») => e», «f») => (g)",
       }},
  };
  for (const auto& test_case : tests) {
    for (const auto& input : test_case.inputs) {
      auto [want, text] = markup::Parse(input);
      std::vector<markup::Range> got;
      auto listener = [&](NodeType node, Lexer::Location loc) {
        if (node == test_case.nt) {
          got.push_back(markup::Range{loc.begin, loc.end});
        }
      };
      Lexer lexer(text);
      Parser parser(listener);
      EXPECT_TRUE(parser.Parse(lexer).ok()) << input;
      EXPECT_THAT(got, testing::UnorderedElementsAreArray(want))
          << test_case.nt << " in " << input;
    }
  }
}

TEST(ParserTest, Errors) {
  auto listener = [](NodeType, Lexer::Location) {};
  for (absl::string_view input :
       {"(a, b)", "()", "(a = (b, c) => d)", "((a) => b", "(a = (b, c)) => d",
        "(a) =>"}) {
    Lexer lexer(input);
    Parser parser(listener);
    EXPECT_FALSE(parser.Parse(lexer).ok()) << input;
  }
}

std::string Repeat(absl::string_view s, int n) {
  std::string ret;
  for (int i = 0; i < n; i++) {
    ret.append(s.data(), s.size());
  }
  return ret;
}

TEST(ParserTest, NestedLookaheadsTakeLinearTime) {
  // Without a cache for the results, every level doubles the time.
  const std::string nested = Repeat("(a = ", 500) + "b" + Repeat(") => c", 500);
  // The cache does not keep all of these results.
  const std::string text = nested + Repeat(", (a = (b)) => (c)", 5000);

  std::map<NodeType, int> count;
  auto listener = [&](NodeType node, Lexer::Location) { count[node]++; };
  Lexer lexer(text);
  Parser parser(listener);
  EXPECT_TRUE(parser.Parse(lexer).ok());
  EXPECT_EQ(count[NodeType::Arrow], 5500);
  EXPECT_EQ(count[NodeType::Paren], 10000);
}

}  // namespace
}  // namespace arrow
