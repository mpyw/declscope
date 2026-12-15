#!/usr/bin/env bash
# Seeds known bugs one at a time and requires a check to catch each one.
# A check that still passes with its bug seeded proves nothing, so this
# fails when one does, or when a bug no longer applies to the code.
#
# It runs the analyzer's code, through the tests. Run it where that is
# allowed. It needs the Lean model built: cd proof && lake build.

set -uo pipefail
cd "$(dirname "$0")/.."

export DECLSCOPE_LEAN_MODEL="$PWD/proof/.lake/build/bin/declscopemodel"
failed=0

# DECLSCOPE_CONTROLS_SHARD=k/n runs only the controls whose place in this file
# is k modulo n, counting from 1, so n runs, one per k, run each control
# once. Each control edits a file in place, so shards run in parallel
# only in checkouts of their own, as CI's jobs are. Unset, all run.
shard=${DECLSCOPE_CONTROLS_SHARD:-1/1}
if ! [[ $shard =~ ^([1-9][0-9]*)/([1-9][0-9]*)$ ]] || [ "${BASH_REMATCH[1]}" -gt "${BASH_REMATCH[2]}" ]; then
    echo "DECLSCOPE_CONTROLS_SHARD is $shard, not k/n with 1 <= k <= n, such as 2/4" >&2
    exit 2
fi
shard_k=${BASH_REMATCH[1]} shard_n=${BASH_REMATCH[2]}
place=0 ran=0
# DECLSCOPE_CONTROLS_FILTER, a bash regex, runs only the controls of the shard whose
# name, file, bug or command it matches, such as finding\.go|Main\.lean.
filter=${DECLSCOPE_CONTROLS_FILTER:-}

# control [--lean] <name> <file> <perl substitution> <command that must fail>
#
# With --lean, the bug is in the Lean model. declscopemodel is built with it,
# and the bug must still build, so that the command catches it, not lake
# build. Then declscopemodel is built again from the restored file, so that
# later controls run the real model.
control() {
    place=$((place + 1))
    if [ $(((place - 1) % shard_n + 1)) -ne "$shard_k" ]; then
        return
    fi
    if [ -n "$filter" ] && ! [[ "$*" =~ $filter ]]; then
        return
    fi
    ran=$((ran + 1))
    local lean=false
    if [ "$1" = --lean ]; then
        lean=true
        shift
    fi
    local name="$1" file="$2" subst="$3"
    shift 3
    if [ ! -f "$file" ]; then
        echo "BROKEN $name: no file $file"
        failed=1
        return
    fi
    local backup unmatched
    backup=$(mktemp)
    cp "$file" "$backup"
    unmatched=$(unmatched_clause "$file" "$subst")
    perl -0pi -e "$subst" "$file"
    if cmp -s "$file" "$backup"; then
        echo "INCONCLUSIVE $name: the bug no longer applies to $file"
        failed=1
    elif [ -n "$unmatched" ]; then
        echo "INCONCLUSIVE $name: part of the bug no longer applies to $file: $unmatched"
        failed=1
    elif $lean && ! rebuild_lean; then
        echo "BROKEN $name: the Lean model doesn't build with the bug, so lake build catches it, not the check"
        failed=1
    elif "$@" >/dev/null 2>&1; then
        echo "MISSED $name: the check passed with the bug seeded"
        failed=1
    else
        echo "caught $name"
    fi
    cp "$backup" "$file"
    rm -f "$backup"
    if $lean && ! rebuild_lean; then
        echo "BROKEN $name: the Lean model doesn't build once $file is restored"
        failed=1
    fi
}

# unmatched_clause <file> <perl substitution> prints the first s/// of a substitution
# that changes nothing in the file. A bug of several clauses of which one has stopped
# matching is a weaker bug, and the check may catch it for another reason, or not.
unmatched_clause() {
    perl -0e '
        my ($file, $subst) = @ARGV;
        open my $fh, "<", $file or die "$file: $!";
        local $/;
        my $orig = <$fh>;
        for my $clause (split m{(?<=/); (?=s/)}, $subst) {
            my $text = $orig;
            eval "\$text =~ $clause; 1" or die "$clause: $@";
            if ($text eq $orig) {
                print $clause;
                last;
            }
        }
    ' "$1" "$2"
}

rebuild_lean() { (cd proof && lake build declscopemodel >/dev/null 2>&1); }

t_naming=(go test -tags leanmodel -count=1 -run TestNamingAgreesWithLean ./internal)
t_boundary=(go test -tags leanmodel -count=1 -run TestBoundaryOffAgreesWithLean ./internal)

# The namespace count (namespacesForFinding). A test declaration counts every
# file, and a non-test one the non-test files alone: Naming.test_ignores_nonTestCount
# and Naming.nonTest_ignores_testFiles, and the rejected rules beside them.
control "a test declaration counts the non-test files alone (#443)" internal/finding.go \
    's/\tif f\.isTest\(\) \{\n\t\treturn c\.namespacesWithTests\n/\tif false \&\& f.isTest() {\n\t\treturn c.namespacesWithTests\n/' \
    "${t_naming[@]}"
control "a non-test declaration counts the test files" internal/finding.go \
    's/\t\treturn c\.namespacesWithTests\n\t\}\n\treturn c\.namespaces\n/\t\treturn c.namespacesWithTests\n\t}\n\treturn c.namespacesWithTests\n/' \
    "${t_naming[@]}"
control "ondemand applies with one namespace" internal/rule/mode.go \
    's/return namespaces > 1/return namespaces >= 1/' \
    "${t_naming[@]}"
# What the rule reaches (qualifyFindingReaches, CanPrefix, namedByToolchain).
control "the core namespace is reached" internal/finding.go \
    's/\tif t\.file\.core \{\n\t\treturn false\n\t\}\n\tswitch \{/\tif false \&\& t.file.core {\n\t\treturn false\n\t}\n\tswitch {/' \
    "${t_naming[@]}"
control "a member is reached" internal/finding.go \
    's/\tcase t\.contained:\n\t\treturn false\n/\tcase t.contained:\n/' \
    "${t_naming[@]}"
control "a method beside its type is reached" internal/finding.go \
    's/\t\tif !t\.foreignMethod\(\) \{\n\t\t\treturn false\n/\t\tif false \&\& !t.foreignMethod() {\n\t\t\treturn false\n/' \
    "${t_naming[@]}"
control "a method filed away from its type is not reached" internal/finding.go \
    's/\tcase t\.kind == kindMethod:\n\t\tif !t\.foreignMethod\(\) \{/\tcase t.kind == kindMethod:\n\t\tif true {/' \
    "${t_naming[@]}"
control "rules.naming.exported is not read" internal/finding.go \
    's/return !isExported\(t\.obj\.Name\(\)\) \|\| opts\.NameExported/return !isExported(t.obj.Name())/' \
    "${t_naming[@]}"
control "a namespace that can take no prefix is reached" internal/finding.go \
    's/\tif !namespace\.CanPrefix\(t\.file\.ns\) \{\n\t\treturn false\n/\tif false \&\& !namespace.CanPrefix(t.file.ns) {\n\t\treturn false\n/' \
    "${t_naming[@]}"
control "a name the toolchain finds is reached" internal/finding.go \
    's/\treturn !t\.namedByToolchain\(pass\.Pkg\)\n/\treturn pass != nil\n/' \
    "${t_naming[@]}"
# What carries the namespace (qualifyFindingFires): Naming.prefix_rule_rejected.
control "the namespace must lead the name" internal/finding.go \
    's/\tif namespace\.Contains\(name, t\.file\.ns\) \{\n\t\treturn false\n/\tif strings.HasPrefix(strings.ToLower(name), strings.ToLower(t.file.ns)) {\n\t\treturn false\n/' \
    "${t_naming[@]}"
control "the vocabulary is not read" internal/finding.go \
    's/\treturn !slices\.ContainsFunc\(opts\.Vocabulary\[namespace\.Key\(t\.file\.ns\)\], /\treturn true || !slices.ContainsFunc(opts.Vocabulary[namespace.Key(t.file.ns)], /' \
    "${t_naming[@]}"
# The switches: each gate reads its own and no other. Naming.fixSwitch_reads_only_fixOffered,
# BoundaryOff.surplus_ignores_boundaryOff and BoundaryOff.boundary_ignores_surplusOff.
control "the report reads rules.naming.fix" internal/finding.go \
    's/\tif !c\.qualifyFindingApplies\(pass, opts, t\) \{\n\t\treturn false\n/\tif !c.qualifyFindingApplies(pass, opts, t) || !opts.NamingFix {\n\t\treturn false\n/' \
    "${t_naming[@]}"
control "rules.boundary: off silences the naming rule" internal/finding.go \
    's/\tif !c\.qualifyFindingApplies\(pass, opts, t\) \{\n\t\treturn false\n/\tif !c.qualifyFindingApplies(pass, opts, t) || !opts.Boundary.Reports() {\n\t\treturn false\n/' \
    "${t_naming[@]}"
control "rules.surplus: off silences the naming rule" internal/finding.go \
    's/\tif !c\.qualifyFindingApplies\(pass, opts, t\) \{\n\t\treturn false\n/\tif !c.qualifyFindingApplies(pass, opts, t) || !opts.Surplus.Reports() {\n\t\treturn false\n/' \
    "${t_naming[@]}"
control "rules.boundary: off silences surplus" internal/surplus.go \
    's/\tif !opts\.Surplus\.Reports\(\) \{\n\t\treturn token\.NoPos, "", false/\tif !opts.Surplus.Reports() || !opts.Boundary.Reports() {\n\t\treturn token.NoPos, "", false/' \
    "${t_boundary[@]}"
control "rules.surplus: off silences boundary" internal/finding.go \
    's/return opts\.Boundary\.Reports\(\) && t\.scope == scope\.Private && len\(c\.crossings\(t\)\) > 0/return opts.Boundary.Reports() \&\& opts.Surplus.Reports() \&\& t.scope == scope.Private \&\& len(c.crossings(t)) > 0/' \
    "${t_boundary[@]}"
control "rules.boundary: off is not read" internal/finding.go \
    's/return opts\.Boundary\.Reports\(\) && t\.scope == scope\.Private && len\(c\.crossings\(t\)\) > 0/return t.scope == scope.Private \&\& len(c.crossings(t)) > 0/' \
    "${t_boundary[@]}"
control "a use from the same namespace crosses" internal/finding.go \
    's/return opts\.Boundary\.Reports\(\) && t\.scope == scope\.Private && len\(c\.crossings\(t\)\) > 0/return opts.Boundary.Reports() \&\& t.scope == scope.Private \&\& len(c.refs[t.obj]) > 0/' \
    "${t_boundary[@]}"

# The proofs hold for any table Main.lean prints, so only the differential
# tests see a bug in it.
control --lean "the Lean table drops the inputs of test files" proof/Main.lean \
    's/for i in Naming\.Input\.all do out\.putStrLn/for i in Naming.Input.all.filter (!·.inTestFile) do out.putStrLn/' \
    "${t_naming[@]}"
control --lean "the Lean table prints the report as the denominator" proof/Main.lean \
    's/\("fires", toJson i\.fires\)/("fires", toJson i.applies)/' \
    "${t_naming[@]}"
control --lean "the Lean table prints the boundary report with boundary on" proof/Main.lean \
    's/\("boundaryFires", toJson i\.boundaryFires\)/("boundaryFires", toJson { i with boundaryOff := false }.boundaryFires)/' \
    "${t_boundary[@]}"
# A bug in the model that a theorem pins fails lake build before any test runs.
control "the Lean port counts the non-test files for every declaration" proof/Declscope/Naming.lean \
    's/def Input\.many \(i : Input\) : Bool := if i\.inTestFile then i\.manyWithTests else i\.manyNonTest/def Input.many (i : Input) : Bool := i.manyNonTest/' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port silences surplus while boundary is off" proof/Declscope/BoundaryOff.lean \
    's/def Input\.surplusFires \(i : Input\) : Bool := !i\.surplusOff && i\.surplusJudged/def Input.surplusFires (i : Input) : Bool := !i.surplusOff \&\& !i.boundaryOff \&\& i.surplusJudged/' \
    bash -c 'cd proof && lake build Declscope'

echo
if [ "$ran" -eq 0 ]; then
    echo "no control ran in shard $shard" >&2
    exit 2
fi
if [ "$failed" -ne 0 ]; then
    echo "$ran controls ran, and at least one is not caught"
    exit 1
fi
echo "all $ran controls caught"
