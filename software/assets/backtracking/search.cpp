// One recursion, two predicates, and a choice of when to check them.
#include <charconv>
#include <cstdint>
#include <cstdlib>
#include <iostream>
#include <numeric>
#include <string_view>
#include <utility>
#include <vector>

enum class Problem { permutation, queens };
enum class Mode { plain, leaf, prune };

struct Search {
    Problem problem;
    Mode mode;
    bool show;
    std::vector<int> a;
    std::uint64_t solutions = 0, nodes = 0, attempts = 0;

    // Positions [0, k) have already been fixed. Is a[k] compatible with them?
    bool compatible(int k) const {
        if (problem == Problem::permutation)
            return k == 0 || std::abs(a[k] - a[k - 1]) >= 2;
        for (int r = 0; r < k; ++r)
            if (std::abs(a[k] - a[r]) == k - r) return false;
        return true;
    }

    // Deliberately visit every position in the leaf baseline, to make the
    // cost of repeatedly inspecting old prefix positions explicit.
    bool valid_leaf() const {
        bool valid = true;
        for (int k = 0; k < static_cast<int>(a.size()); ++k)
            if (!compatible(k)) valid = false;
        return valid;
    }

    void visit(int k) {
        ++nodes;
        if (k == static_cast<int>(a.size())) {
            if (mode == Mode::leaf && !valid_leaf()) return;
            ++solutions;
            if (show) {
                for (int j = 0; j < k; ++j)
                    std::cout << (j ? " " : "") << a[j];
                std::cout << '\n';
            }
            return;
        }
        for (int i = k; i < static_cast<int>(a.size()); ++i) {
            ++attempts;
            std::swap(a[k], a[i]);                        // choose
            if (mode != Mode::prune || compatible(k))
                visit(k + 1);                            // explore
            std::swap(a[k], a[i]);                        // undo, even on rejection
        }
    }
};

int main(int argc, char** argv) {
    auto usage = [] {
        std::cerr << "usage: search perm|queens plain|leaf|prune N [--show]\n"
                     "N: 1..10; plain is for unconstrained permutations only\n";
        return 2;
    };
    if (argc < 4 || argc > 5) return usage();
    std::string_view problem = argv[1], mode = argv[2], size = argv[3];
    int n = 0;
    auto [end, ec] = std::from_chars(size.data(), size.data() + size.size(), n);
    if (ec != std::errc{} || end != size.data() + size.size() || n < 1 || n > 10 ||
        (argc == 5 && std::string_view(argv[4]) != "--show") ||
        (problem != "perm" && problem != "queens") ||
        (mode != "plain" && mode != "leaf" && mode != "prune") ||
        (mode == "plain" && problem != "perm")) return usage();

    Search search{problem == "perm" ? Problem::permutation : Problem::queens,
                  mode == "plain" ? Mode::plain : mode == "leaf" ? Mode::leaf : Mode::prune,
                  argc == 5, std::vector<int>(n)};
    std::iota(search.a.begin(), search.a.end(), 1);
    search.visit(0);
    std::cout << "solutions=" << search.solutions << " nodes=" << search.nodes
              << " attempts=" << search.attempts << '\n';
}
