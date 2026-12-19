CXX ?= c++
CXXFLAGS ?= -O2 -Wall -Wextra -pedantic

.PHONY: all test clean
all: search

search: search.cpp
	$(CXX) $(CPPFLAGS) $(CXXFLAGS) -std=c++17 $< -o $@

test: search
	sh test.sh

clean:
	$(RM) search
