#!/usr/bin/env bash
# Builds the proofs, and fails when a theorem rests on an axiom beyond
# Lean's standard three, such as sorryAx. Before that, it fails on a file
# under Declscope/ that Declscope.lean doesn't import, which lake
# never builds, and on the escape hatches below, in every Lean file,
# Main.lean included, since declscopemodel is built from it.

set -euo pipefail
cd "$(dirname "$0")"

status=0
# shellcheck source=code_of.sh
source ./code_of.sh

# Sanity-check code_of on literals and nested comments so scanner regressions
# fail loudly rather than silently dropping theorems or banned constructs.
# A heredoc inside $(...) does not parse in bash 3.2, macOS's /bin/bash, when it
# holds an unmatched quote, so read it into the variable instead.
IFS= read -r -d '' scanner_sample <<'EOF' || true
def q : Char := '"'
def r : String := r#"not " a comment -- /- "#
def e : String := "escaped \" quote"
/- outer /- theorem hidden_in_comment : True := trivial -/ still comment -/
theorem visible_after_literals : True := trivial
def z : Char := '"'
EOF
scanner_out=$(code_of <<<"$scanner_sample")
if ! grep -qx 'theorem visible_after_literals : True := trivial' <<<"$scanner_out" || grep -q 'hidden_in_comment' <<<"$scanner_out"; then
    echo "verify.sh: code_of self-check failed" >&2
    exit 1
fi

while read -r f; do
    module=$(sed -e 's|/|.|g' -e 's|\.lean$||' <<<"$f")
    if ! code_of Declscope.lean | grep -qx "import $module"; then
        echo "Declscope.lean doesn't import $module, so lake build never checks $f" >&2
        status=1
    fi
done < <(find Declscope -name '*.lean' | sort)

# A declared axiom that no theorem uses yet escapes the axiom check below.
# implemented_by, extern, and unsafe give a definition compiled code that
# no proof is about, and declscopemodel, which the differential tests run, is
# that code. skipKernelTC skips the kernel. sorry, admit, and native_decide
# also show in the axioms below, but this names the line.
banned='\b(axiom|sorry|admit|native_decide|unsafe|implemented_by|extern)\b|debug\.skipKernelTC'
while read -r f; do
    if hits=$(code_of "$f" | grep -nE "$banned"); then
        while IFS= read -r hit; do echo "$f:$hit" >&2; done <<<"$hits"
        status=1
    fi
done < <(find Declscope -name '*.lean' | sort; echo Declscope.lean; echo Main.lean; echo Axioms.lean)
if [ "$status" -ne 0 ]; then
    echo "verify.sh: the proofs above are not checked as written" >&2
    exit 1
fi

lake build
if ! diff <(./theorems.sh) <(grep '^#print axioms' Axioms.lean | sort) >&2; then
    echo "Axioms.lean doesn't list every theorem: rerun ./theorems.sh into it" >&2
    exit 1
fi
printed=$(lake env lean Axioms.lean)
echo "$printed"

theorems=$(grep -c '^#print axioms' Axioms.lean)
if [ "$(grep -c -E "depends on axioms|does not depend on any axioms" <<<"$printed")" -ne "$theorems" ]; then
    echo "not every theorem printed its axioms" >&2
    exit 1
fi
extra=$(grep -o 'axioms: \[[^]]*\]' <<<"$printed" | tr -d '[]' | sed 's/axioms: //' | tr ',' '\n' | tr -d ' ' | grep -v -x -e propext -e Classical.choice -e Quot.sound -e '' || true)
if [ -n "$extra" ]; then
    echo "a theorem rests on more than the standard axioms: $extra" >&2
    exit 1
fi
