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
# rapid writes .fail files under testdata/rapid/, shrinks for up to 30s on
# failure, and picks a fresh random seed per run. Controls expect tests to fail,
# must never write to the checkout, and must stay deterministic across runs.
# 400 checks match CI's Test job and the 400 fixed seeds the generated-package
# tests ran before they moved to rapid.
export RAPID_CHECKS=400
export RAPID_NOFAILFILE=1
export RAPID_SHRINKTIME=0s
export RAPID_SEED=1

# DECLSCOPE_CONTROLS_SHARD=k/n runs only the controls whose place in this file
# is k modulo n, counting from 1, so n runs, one per k, run each control
# once. Unset, all run.
shard=${DECLSCOPE_CONTROLS_SHARD:-1/1}
if ! [[ $shard =~ ^([1-9][0-9]*)/([1-9][0-9]*)$ ]] || [ "${BASH_REMATCH[1]}" -gt "${BASH_REMATCH[2]}" ]; then
    echo "DECLSCOPE_CONTROLS_SHARD is $shard, not k/n with 1 <= k <= n, such as 2/4" >&2
    exit 2
fi
shard_k=${BASH_REMATCH[1]} shard_n=${BASH_REMATCH[2]}
# DECLSCOPE_CONTROLS_FILTER, a bash regex, runs only the controls of the shard whose
# name, file, bug or command it matches, such as finding\.go|Main\.lean.
filter=${DECLSCOPE_CONTROLS_FILTER:-}
# DECLSCOPE_CONTROLS_JOBS is how many controls on Go files run at once. The
# default is the number of CPUs.
jobs_max=${DECLSCOPE_CONTROLS_JOBS:-$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 2)}
if ! [[ $jobs_max =~ ^[1-9][0-9]*$ ]]; then
    echo "DECLSCOPE_CONTROLS_JOBS is $jobs_max, not a positive number" >&2
    exit 2
fi

# Colors on a terminal and in GitHub Actions, unless NO_COLOR is set.
c_green= c_red= c_yellow= c_dim= c_off=
if [ -z "${NO_COLOR:-}" ] && { [ -t 1 ] || [ "${GITHUB_ACTIONS:-}" = true ]; }; then
    c_green=$'\033[32m' c_red=$'\033[1;31m' c_yellow=$'\033[33m' c_dim=$'\033[2m' c_off=$'\033[0m'
fi

# Each control writes its outcome to $work/<place>, then the seconds it took to
# $work/<place>.secs. A line is printed as each finishes, and the outcomes in
# the order of this file once all have.
work=$(mktemp -d)
place=0 ran=0 counting=false finished=0 start=$SECONDS
running=()

# control [--lean] <name> <file> <perl substitution> <command that must fail>
#
# A bug in a Go file is never written to the checkout. The edited copy reaches
# the go command through -overlay, set in GOFLAGS so that the go commands the
# tests start build it too. So controls on Go files run in parallel.
#
# A bug in any other file is written in place, so it runs alone: the running
# controls finish first, and later ones wait for it.
#
# With --lean, the bug is in the Lean model. declscopemodel is built with it,
# and the bug must still build, so that the command catches it, not lake
# build. Then declscopemodel is built again from the restored file, so that
# later controls run the real model.
#
# A bug in a Go file must still compile, tests included, so that the command
# catches it, not the compiler.
control() {
    place=$((place + 1))
    if [ $(((place - 1) % shard_n + 1)) -ne "$shard_k" ]; then
        return
    fi
    if [ -n "$filter" ] && ! [[ "$*" =~ $filter ]]; then
        return
    fi
    ran=$((ran + 1))
    if $counting; then
        return
    fi
    local lean=false
    if [ "$1" = --lean ]; then
        lean=true
        shift
    fi
    if ! $lean && [[ $2 == *.go ]]; then
        while [ "$(jobs -rp | wc -l)" -ge "$jobs_max" ]; do
            print_finished
            sleep 0.2
        done
        timed overlay_control "$@" &
        running+=("$place")
    else
        if [ ${#running[@]} -gt 0 ]; then
            progress "${c_dim}$(printf "%-12s" waiting)${c_off}" "for $(jobs -rp | wc -l | tr -d " ") running controls, to run $1 alone"
            while [ ${#running[@]} -gt 0 ]; do
                print_finished
                sleep 0.2
            done
        fi
        wait
        running+=("$place")
        timed in_place_control "$lean" "$@"
        print_finished
    fi
}

# timed <function> <args> runs a control, writing its outcome and the seconds
# it took.
timed() {
    local t0=$SECONDS
    "$@" >"$work/$place" 2>&1
    echo $((SECONDS - t0)) >"$work/$place.secs"
}

# print_finished prints a line for each running control that has finished.
print_finished() {
    local p line still=()
    for p in ${running[@]+"${running[@]}"}; do
        if [ ! -f "$work/$p.secs" ]; then
            still+=("$p")
            continue
        fi
        finished=$((finished + 1))
        if [ ! -s "$work/$p" ]; then
            echo "BROKEN control $p: it wrote no outcome" >"$work/$p"
        fi
        while IFS= read -r line; do
            progress "$(colored "${line%% *}")" "${line#* }  ${c_dim}$(cat "$work/$p.secs")s${c_off}"
        done <"$work/$p"
    done
    running=(${still[@]+"${still[@]}"})
}

# progress <kind> <text> prints a line with the count of finished controls and
# the time since the start.
progress() {
    local secs=$((SECONDS - start))
    printf '%s%*d/%d  %d:%02d%s  %-12s  %s\n' "$c_dim" "${#total}" "$finished" "$total" \
        $((secs / 60)) $((secs % 60)) "$c_off" "$1" "$2"
}

colored() {
    case $1 in
    caught) printf '%s%-12s%s' "$c_green" "$1" "$c_off" ;;
    MISSED) printf '%s%-12s%s' "$c_red" "$1" "$c_off" ;;
    *) printf '%s%-12s%s' "$c_yellow" "$1" "$c_off" ;;
    esac
}

# seed <name> <file> <perl substitution> <copy> writes the file with the bug to
# copy. It prints why the control proves nothing when the bug does not apply.
seed() {
    local name="$1" file="$2" subst="$3" copy="$4" unmatched
    if [ ! -f "$file" ]; then
        echo "BROKEN $name: no file $file"
        return 1
    fi
    cp "$file" "$copy"
    unmatched=$(unmatched_clause "$file" "$subst")
    perl -0pi -e "$subst" "$copy"
    if cmp -s "$file" "$copy"; then
        echo "INCONCLUSIVE $name: the bug no longer applies to $file"
        return 1
    elif [ -n "$unmatched" ]; then
        echo "INCONCLUSIVE $name: part of the bug no longer applies to $file: $unmatched"
        return 1
    fi
}

# check <name> <log> <command> runs the command that must fail. A test that
# times out also fails, but proves nothing about the bug.
check() {
    local name="$1" log="$2"
    shift 2
    if "$@" >"$log" 2>&1; then
        echo "MISSED $name: the check passed with the bug seeded"
    elif grep -q 'test timed out after' "$log"; then
        echo "INCONCLUSIVE $name: the check timed out, so it proves nothing"
    else
        echo "caught $name"
    fi
}

native_path() {
    if command -v cygpath >/dev/null 2>&1; then
        cygpath -m "$1"
    else
        printf '%s' "$1"
    fi
}

# quote_goflag quotes one argument for Go's GOFLAGS parser (cmd/go/internal/quoted),
# which splits on whitespace and honors single and double quotes without backslash escapes.
quote_goflag() {
    case $1 in
    *[\'\"[:space:]]*)
        if [[ $1 != *\'* ]]; then
            printf "'%s'" "$1"
        else
            printf '"%s"' "$1"
        fi
        ;;
    *) printf '%s' "$1" ;;
    esac
}

overlay_control() {
    local name="$1" file="$2" subst="$3"
    shift 3
    local dir copy overlay_path
    dir=$(mktemp -d "$work/overlay.XXXXXX")
    copy="$dir/$(basename "$file")"
    seed "$name" "$file" "$subst" "$copy" || return
    perl -MJSON::PP -e 'print encode_json({Replace => {$ARGV[0] => $ARGV[1]}}), "\n"' \
        "$(native_path "$PWD/$file")" "$(native_path "$copy")" >"$dir/overlay.json"
    overlay_path=$(native_path "$dir/overlay.json")
    export GOFLAGS="${GOFLAGS:+$GOFLAGS }$(quote_goflag "-overlay=$overlay_path")"
    if ! go test -tags leanmodel -count=1 -run "^\$" "./$(dirname "$file")" >/dev/null 2>&1; then
        echo "BROKEN $name: the bug doesn't compile, so the compiler catches it, not the check"
    else
        check "$name" "$dir/log" "$@"
    fi
}

in_place_control() {
    local lean="$1" name="$2" file="$3" subst="$4"
    shift 4
    local seeded
    seeded=$(mktemp "$work/seeded.XXXXXX")
    seed "$name" "$file" "$subst" "$seeded" || return
    pending_file=$file pending_backup=$(mktemp "$work/backup.XXXXXX")
    cp "$file" "$pending_backup"
    cp "$seeded" "$file"
    if $lean && ! rebuild_lean; then
        echo "BROKEN $name: the Lean model doesn't build with the bug, so lake build catches it, not the check"
    else
        check "$name" "$seeded.log" "$@"
    fi
    restore_pending
    if $lean && ! rebuild_lean; then
        echo "BROKEN $name: the Lean model doesn't build once $file is restored"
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

# restore_pending puts back the file a control edits in place. The trap runs it
# when the script stops, so an interrupted run leaves no bug seeded.
pending_file= pending_backup=
restore_pending() {
    if [ -n "$pending_file" ]; then
        cp "$pending_backup" "$pending_file"
        pending_file= pending_backup=
    fi
}
cleanup() {
    restore_pending
    if [ -n "$work" ] && [ -d "$work" ]; then
        rm -r -- "$work"
    fi
}
trap cleanup EXIT
trap 'kill $(jobs -p) 2>/dev/null; wait; cleanup; exit 130' INT TERM

# Each control names the packages whose Go tests must catch its bug: the one
# the bug is in (t_internal also holds the small packages internal builds on),
# and the root package, which runs the analyzer over the
# testdata/src fixtures. A whole package runs, so any test in it may catch the
# bug. The differential tests of the models proof/ keeps catch bugs in the
# code those models hold.
t_internal=(go test -count=1 . ./internal ./internal/directive ./internal/rule)
t_config=(go test -count=1 . ./internal/config)
t_shrink=(go test -count=1 ./internal/shrink)
t_rename_selections=(go test -count=1 -run TestRenameSelections ./internal)
# The checks of //declscope:shared(test): the table and the generated packages
# in internal, the fixtures in the root package, and the directive parser.
t_sharedtest=(go test -count=1 -run 'SharedTest|Scope|Whole|Converge' . ./internal ./internal/scope ./internal/directive)
t_shrink_judge=(go test -tags leanmodel -count=1 -run TestShrinkJudgeAgreesWithLean ./internal/shrink)

controls() {

# The namespace count (namespacesForFinding). A test declaration counts every
# file, and a non-test one the non-test files alone.
control "a test declaration counts the non-test files alone (#443)" internal/finding.go \
    's/\tif f\.isTest\(\) \{\n\t\treturn c\.namespacesWithTests\n/\tif false \&\& f.isTest() {\n\t\treturn c.namespacesWithTests\n/' \
    "${t_internal[@]}"
control "a non-test declaration counts the test files" internal/finding.go \
    's/\t\treturn c\.namespacesWithTests\n\t\}\n\treturn c\.namespaces\n/\t\treturn c.namespacesWithTests\n\t}\n\treturn c.namespacesWithTests\n/' \
    "${t_internal[@]}"
control "ondemand applies with one namespace" internal/rule/mode.go \
    's/return namespaces > 1/return namespaces >= 1/' \
    "${t_internal[@]}"
# What the rule reaches (qualifyFindingReaches, CanPrefix, namedByToolchain).
# The core check has no control: the core namespace is empty, and CanPrefix
# rejects an empty namespace too, so dropping the check changes no verdict.
control "a member is reached" internal/finding.go \
    's/\tcase t\.contained:\n\t\treturn false\n/\tcase t.contained:\n/' \
    "${t_internal[@]}"
control "a method beside its type is reached" internal/finding.go \
    's/\t\tif !t\.foreignMethod\(\) \{\n\t\t\treturn false\n/\t\tif false \&\& !t.foreignMethod() {\n\t\t\treturn false\n/' \
    "${t_internal[@]}"
control "a method filed away from its type is not reached" internal/finding.go \
    's/\tcase t\.kind == kindMethod:\n\t\tif !t\.foreignMethod\(\) \{/\tcase t.kind == kindMethod:\n\t\tif true {/' \
    "${t_internal[@]}"
control "rules.naming.exported is not read" internal/finding.go \
    's/return !isExported\(t\.obj\.Name\(\)\) \|\| opts\.NameExported/return !isExported(t.obj.Name())/' \
    "${t_internal[@]}"
control "a namespace that can take no prefix is reached" internal/finding.go \
    's/\tif !namespace\.CanPrefix\(t\.file\.ns\) \{\n\t\treturn false\n/\tif false \&\& !namespace.CanPrefix(t.file.ns) {\n\t\treturn false\n/' \
    "${t_internal[@]}"
control "a name the toolchain finds is reached" internal/finding.go \
    's/\treturn !t\.namedByToolchain\(pass\.Pkg\)\n/\treturn pass != nil\n/' \
    "${t_internal[@]}"
# What carries the namespace (qualifyFindingFires).
control "the namespace must lead the name" internal/finding.go \
    's/\tif namespace\.Contains\(name, t\.file\.ns\) \{\n\t\treturn false\n/\tif strings.HasPrefix(strings.ToLower(name), strings.ToLower(t.file.ns)) {\n\t\treturn false\n/' \
    "${t_internal[@]}"
control "the vocabulary is not read" internal/finding.go \
    's/\treturn !slices\.ContainsFunc\(opts\.Vocabulary\[namespace\.Key\(t\.file\.ns\)\], /\treturn true || !slices.ContainsFunc(opts.Vocabulary[namespace.Key(t.file.ns)], /' \
    "${t_internal[@]}"
# The switches: each gate reads its own and no other.
control "the report reads rules.naming.fix" internal/finding.go \
    's/\tif !c\.qualifyFindingApplies\(pass, opts, t\) \{\n\t\treturn false\n/\tif !c.qualifyFindingApplies(pass, opts, t) || !opts.NamingFix {\n\t\treturn false\n/' \
    "${t_internal[@]}"
control "rules.boundary: off silences the naming rule" internal/finding.go \
    's/\tif !c\.qualifyFindingApplies\(pass, opts, t\) \{\n\t\treturn false\n/\tif !c.qualifyFindingApplies(pass, opts, t) || !opts.Boundary.Reports() {\n\t\treturn false\n/' \
    "${t_internal[@]}"
control "rules.surplus: off silences the naming rule" internal/finding.go \
    's/\tif !c\.qualifyFindingApplies\(pass, opts, t\) \{\n\t\treturn false\n/\tif !c.qualifyFindingApplies(pass, opts, t) || !opts.Surplus.Reports() {\n\t\treturn false\n/' \
    "${t_internal[@]}"
control "rules.boundary: off silences surplus" internal/surplus.go \
    's/\tif !opts\.Surplus\.Reports\(\) \{\n\t\treturn token\.NoPos, "", false/\tif !opts.Surplus.Reports() || !opts.Boundary.Reports() {\n\t\treturn token.NoPos, "", false/' \
    "${t_internal[@]}"
control "rules.surplus: off silences boundary" internal/finding.go \
    's/return opts\.Boundary\.Reports\(\) && len\(c\.violations\(t\)\) > 0/return opts.Boundary.Reports() \&\& opts.Surplus.Reports() \&\& len(c.violations(t)) > 0/' \
    "${t_internal[@]}"
control "rules.boundary: off is not read" internal/finding.go \
    's/return opts\.Boundary\.Reports\(\) && len\(c\.violations\(t\)\) > 0/return len(c.violations(t)) > 0/' \
    "${t_internal[@]}"
control "a use from the same namespace crosses" internal/finding.go \
    's/return opts\.Boundary\.Reports\(\) && len\(c\.violations\(t\)\) > 0/return opts.Boundary.Reports() \&\& t.scope == scope.Private \&\& len(c.refs[t.obj]) > 0/' \
    "${t_internal[@]}"


# Scope resolution (bindAtScopeSite, Decl.Merge, isInertScopeSite).
control "the file outranks the container" internal/scopesite.go \
    's/chain := \[\]directive\.Decl\{dir, dir\.BeneathScope\(\), container, container\.BeneathScope\(\), file\}/chain := []directive.Decl{dir, dir.BeneathScope(), file, container, container.BeneathScope()}/' \
    "${t_internal[@]}"
control "a spec's own directive does not replace its block's" internal/directive/directive.go \
    's/\tif inner\.HasScope \{\n\t\tif d\.HasScope \{/\tif inner.HasScope \&\& !d.HasScope {\n\t\tif d.HasScope {/' \
    "${t_internal[@]}"
control "a type's directive is named as the member's own" internal/scopesite.go \
    's/levels := \[\]boundLevel\{boundAtDecl, boundAtDecl, boundAtContainer, boundAtContainer, boundAtFile\}/levels := []boundLevel{boundAtDecl, boundAtDecl, boundAtDecl, boundAtContainer, boundAtFile}/' \
    "${t_internal[@]}"
control "exportedness does not fix the scope a directive is judged against" internal/scopesite.go \
    's/\tif isExported\(name\) \{\n\t\treturn scope\.Shared, true\n/\tif isExported(name) {\n\t\treturn scope.Shared, false\n/' \
    "${t_internal[@]}"
# The boundary fix (boundaryFindingFixOffered, unboundAtScopeSite).
control "the boundary fix is offered where a level stated the scope" internal/finding.go \
    's/\t\t\/\/ level that stated private\.\n\t\treturn 0, false\n/\t\t\/\/ level that stated private.\n\t\treturn scope.Shared, true\n/' \
    "${t_internal[@]}"
control "a type's fix is offered over a member's own shared" internal/finding.go \
    's/\tif t\.kind == kindType && c\.unboundAtScopeSite\(opts, t, to\) \{\n\t\treturn 0, false/\tif false \&\& t.kind == kindType \&\& c.unboundAtScopeSite(opts, t, to) {\n\t\treturn 0, false/' \
    "${t_internal[@]}"
control "a member's directive that decides nothing withholds the type's fix" internal/scopesite.go \
    's/m\.boundAt == boundAtDecl && m\.decided && m\.scope == to/m.boundAt == boundAtDecl \&\& m.scope == to/' \
    "${t_internal[@]}"
control "rules.unused: off withholds the type's fix" internal/scopesite.go \
    's/\tif !opts\.Unused\.Reports\(\) \{\n\t\treturn false\n\t\}\n\treturn slices\.ContainsFunc\(c\.targets/\tif false \&\& !opts.Unused.Reports() {\n\t\treturn false\n\t}\n\treturn slices.ContainsFunc(c.targets/' \
    "${t_internal[@]}"
# The member's own fix (subsumedByReport).
control "a member is fixed beside its widened type" internal/report.go \
    's/\tif to, ok := widened\[t\.ownerObj\]; ok && f\.insert <= to \{/\tif to, ok := widened[t.ownerObj]; false \&\& ok \&\& f.insert <= to {/' \
    "${t_internal[@]}"
control "the partial pass fixes a member of a type the default left private" internal/report.go \
    's/owner\.boundAt == boundAtDefault && c\.unseen\(pass\)\.all/owner.boundAt == boundAtDefault \&\& c.unseen(pass).all \&\& false/' \
    "${t_internal[@]}"
# The narrowing (surplusNarrowedByTypeFix).
control "loose surplus narrows a type's members" internal/surplus.go \
    's/if !opts\.Surplus\.ReportsDeclarations\(\) \|\| opts\.Unexported != scope\.Private \{/if !opts.Surplus.Reports() || opts.Unexported != scope.Private {/' \
    "${t_internal[@]}"
control "a pass that cannot read every file narrows" internal/surplus.go \
    's/\tif s\.blind \{\n\t\treturn nil\n\t\}\n\tif c\.surplusMembers == nil \{/\tif false \&\& s.blind {\n\t\treturn nil\n\t}\n\tif c.surplusMembers == nil {/' \
    "${t_internal[@]}"
control "an exported member is narrowed" internal/surplus.go \
    's/return !isExported\(t\.obj\.Name\(\)\) && t\.boundAt != boundAtDecl &&/return t.boundAt != boundAtDecl \&\&/' \
    "${t_internal[@]}"
control "an ignore of surplus does not excuse a member" internal/surplus.go \
    's/s\.needs\(c, t\) < to && !c\.ignoreWouldSilence\(t, rule\.Surplus\)/s.needs(c, t) < to \&\& !c.ignoreWouldSilence(t, rule.Boundary)/' \
    "${t_internal[@]}"
control "a member is narrowed beside an excused name on its line" internal/surplus.go \
    's/(for _, names := range surplusEntries\(c\.surplusMembers\[typ\.obj\]\) \{\n\t\t)if slices\.ContainsFunc\(names, func\(t \*target\) bool \{ return !wide\(t\) \}\) \{/$1if !wide(names[0]) {/' \
    "${t_internal[@]}"

# The chain of config files (resolve, File.Apply, FindChain).
control "a file that leaves qualify unset resets it" internal/config/config.go \
    's/\t\topts\.Qualify = m\n\t\}\n/\t\topts.Qualify = m\n\t} else {\n\t\topts.Qualify = rule.QualifyModeNever\n\t}\n/' \
    "${t_config[@]}"
control "the nearest config file is applied first" internal/config/config.go \
    's/\tslices\.Reverse\(found\)\n//' \
    "${t_config[@]}"
control "an empty vocabulary list clears the words (#435)" internal/config/config.go \
    's/\t\t\tif len\(words\) > 0 \{\n\t\t\t\tmerged\[key\] = words/\t\t\tif true {\n\t\t\t\tmerged[key] = words/' \
    "${t_config[@]}"
control "a nearer vocabulary replaces the whole map" internal/config/config.go \
    's/\t\tmaps\.Copy\(merged, opts\.Vocabulary\)\n//' \
    "${t_config[@]}"
control "a vocabulary key is not read as its namespace (#437)" internal/config/config.go \
    's/key := namespace\.Key\(written\)/key, _ := written, namespace.Key(written)/' \
    "${t_config[@]}"
# The filter down the chain (File.Apply, Options.Skips, filterMatches).
control "a nearer only replaces the one above" internal/config/config.go \
    's/opts\.Only = append\(opts\.Only, patternsIn\(f\.Filter\.Only, base\)\)/opts.Only = [][]internal.FilterPattern{patternsIn(f.Filter.Only, base)}/' \
    "${t_config[@]}"
control "a nearer omit replaces the ones above" internal/config/config.go \
    's/opts\.Omit = append\(opts\.Omit, patternsIn\(f\.Filter\.Omit, base\)\.\.\.\)/opts.Omit = patternsIn(f.Filter.Omit, base)/' \
    "${t_config[@]}"
control "an empty only matches nothing" internal/config/config.go \
    's/\tif len\(f\.Filter\.Only\) > 0 \{/\tif true {/' \
    "${t_config[@]}"
control "a list matches through its first pattern alone" internal/filter.go \
    's/\tfor _, m := range ms \{\n\t\tif m\.match\(path\) \{/\tfor _, m := range ms[:min(1, len(ms))] {\n\t\tif m.match(path) {/' \
    "${t_internal[@]}"
# The filter report's blame (CancelledAbove, NearestOnly).
control "the filter report counts a path an omit removes" internal/options.go \
    's/\t\t!filterMatches\(o\.omitRE, path\) && o\.Skips\(path\)/\t\to.Skips(path)/' \
    "${t_internal[@]}"
control "the filter report reads the outermost only" internal/options.go \
    's/filterMatches\(o\.onlyRE\[len\(o\.onlyRE\)-1\], path\)/filterMatches(o.onlyRE[0], path)/' \
    "${t_internal[@]}"
control "the filter report names the outermost only" internal/options.go \
    's/group := o\.Only\[len\(o\.Only\)-1\]/group := o.Only[0]/' \
    "${t_internal[@]}"

# The unused rule on a scope directive (judgeAtScopeSite, reportUnusedScopeSites),
# and the deletion strict offers (scopesiteRemovals.decide).
control "strict judges only the declarations that take the directive" internal/scopesite.go \
    's/\t\tif d\.Scope != outer \{/\t\tif first == nil \&\& d.Scope != outer {/' \
    "${t_internal[@]}"
control "strict reports no redundant directive" internal/scopesite.go \
    's/unused := func\(s \*scopeSite\) bool \{ return !s\.bound \|\| strict && s\.redundant\(\) \}/unused := func(s *scopeSite) bool { return !s.bound }/' \
    "${t_internal[@]}"
control "the deletion ignores that it would reword a surviving outer report" internal/scopesite.go \
    's/!outer\.redundant\(\) \|\| r\.reported\[outer\] && r\.rewordedByTakers\(s, outer\)/!outer.redundant()/' \
    "${t_internal[@]}"
control "the deletion binds an unused outer directive" internal/scopesite.go \
    's/!outer\.redundant\(\) \|\| r\.reported\[outer\] && r\.rewordedByTakers\(s, outer\)/r.reported[outer] \&\& outer.redundant() \&\& r.rewordedByTakers(s, outer)/' \
    "${t_internal[@]}"
control "a surviving outer report withholds the deletion though it reads the same" internal/scopesite.go \
    's/r\.reported\[outer\] && r\.rewordedByTakers\(s, outer\)/r.reported[outer]/' \
    "${t_internal[@]}"
control "the deletion forgets that an outer report becomes taken" internal/scopesite.go \
    's/\tafter\.taken = true\n\tafter\.decls = slices/\tafter.decls = slices/' \
    "${t_internal[@]}"
control "the deletion looks only at the nearest outer directive" internal/scopesite.go \
    's/\t\t\tif _, deleted := r\.edit\(outer\); deleted \{\n\t\t\t\tcontinue\n\t\t\t\}/\t\t\tif _, deleted := r.edit(outer); deleted {\n\t\t\t\tbreak\n\t\t\t}/' \
    "${t_internal[@]}"
control "the deletion counts an unreported outer directive as deleted" internal/scopesite.go \
    's/\tif !r\.reported\[s\] \|\| !r\.decide\(s\) \{/\tif !r.decide(s) {/' \
    "${t_internal[@]}"
control "the deletion promotes a discarded scope directive" internal/scopesite.go \
    's/\tif !s\.redundant\(\) \|\| s\.dir\.HasExtraScope \{/\tif !s.redundant() {/' \
    "${t_internal[@]}"
control "the deletion hands a declaration to a shared directive surplus judges" internal/scopesite.go \
    's/\t\t\tif surplusReads && outer\.dir\.Scope != scope\.Private \{/\t\t\tif false \&\& surplusReads \&\& outer.dir.Scope != scope.Private {/' \
    "${t_internal[@]}"
# The guards of the deletion that read uses.
control "the deletion moves a boundary report" internal/scopesite.go \
    's/\t\tif r\.opts\.Boundary\.Reports\(\) && r\.violates\(t\) \{/\t\tif false \&\& r.opts.Boundary.Reports() \&\& r.violates(t) {/' \
    "${t_internal[@]}"
control "rules.boundary: off still withholds the deletion" internal/scopesite.go \
    's/\t\tif r\.opts\.Boundary\.Reports\(\) && r\.violates\(t\) \{/\t\tif r.violates(t) {/' \
    "${t_internal[@]}"
control "a name in a file the build excludes is not a crossing to the deletion" internal/scopesite.go \
    's/\tif r\.c\.mayViolateUnseen\(r\.pass, t\) \{\n\t\treturn true\n\t\}\n//' \
    "${t_internal[@]}"
control "a pass that cannot read every file offers the deletion" internal/scopesite.go \
    's/\tif r\.c\.unseen\(r\.pass\)\.all \{\n\t\treturn false/\tif false \&\& r.c.unseen(r.pass).all {\n\t\treturn false/' \
    "${t_internal[@]}"
control "the deletion hands a field to its widened type" internal/scopesite.go \
    's/\t\tif to, ok := r\.widened\[t\.ownerObj\]; ok && t\.contained && to != s\.dir\.Scope \{/\t\tif to, ok := r.widened[t.ownerObj]; false \&\& ok \&\& t.contained \&\& to != s.dir.Scope {/' \
    "${t_internal[@]}"
control "a widened type withholds the deletion of a field's //declscope:shared" internal/scopesite.go \
    's/\t\tif to, ok := r\.widened\[t\.ownerObj\]; ok && t\.contained && to != s\.dir\.Scope \{/\t\tif _, ok := r.widened[t.ownerObj]; ok \&\& t.contained {/' \
    "${t_internal[@]}"
control "the deletion leaves an ignore of surplus answering nothing" internal/scopesite.go \
    's/\t\tif surplusReads && r\.c\.ignoreWouldSilence\(t, rule\.Surplus\) \{/\t\tif false \&\& surplusReads \&\& r.c.ignoreWouldSilence(t, rule.Surplus) {/' \
    "${t_internal[@]}"
# The unused rule on an ignore (reportUnusedIgnores, silencedByFileIgnore).
control "a bare ignore answers its sibling" internal/ignore.go \
    's/if ig\.Pos != s\.ig\.Pos && slices\.Contains\(ig\.Rules, rule\.Unused\) \{/if ig.Pos != s.ig.Pos \&\& ig.Covers(rule.Unused) {/' \
    "${t_internal[@]}"
control "an ignore naming unused answers its own report" internal/ignore.go \
    's/if ig\.Pos != s\.ig\.Pos && slices\.Contains\(ig\.Rules, rule\.Unused\) \{/if slices.Contains(ig.Rules, rule.Unused) {/' \
    "${t_internal[@]}"
control "a file-level ignore answers its own report" internal/ignore.go \
    's/\t\tif ig\.Pos != p\.Pos && ig\.Covers\(p\.Rule\) \{/\t\tif ig.Covers(p.Rule) {/' \
    "${t_internal[@]}"
control "an ignore that answers another is still reported" internal/ignore.go \
    's/\t\tif s\.used \|\| bySibling\[s\] \{/\t\tif bySibling[s] {/' \
    "${t_internal[@]}"
# surplus (computeSurplus, computeSurplusDeclarations, surplusEnclosed).
control "an exported declaration keeps no directive alive" internal/surplus.go \
    's/if stated == scope\.Shared && isExported\(t\.obj\.Name\(\)\) \{/if false \&\& stated == scope.Shared \&\& isExported(t.obj.Name()) {/' \
    "${t_internal[@]}"
control "strict reports a declaration another namespace reaches" internal/surplus.go \
    's/\t\t\tneed\(t\) < t\.scope && !t\.namedByToolchain\(pass\.Pkg\)/\t\t\t!t.namedByToolchain(pass.Pkg)/' \
    "${t_internal[@]}"
control "strict reports under a directive loose reports" internal/surplus.go \
    's/return surplusEnclosed\(opts, t\) && !leaving\[t\] && !s\.fired\[t\.boundBy\.ScopePos\] &&/return surplusEnclosed(opts, t) \&\& !leaving[t] \&\&/' \
    "${t_internal[@]}"
control "strict judges under the shared default" internal/surplus.go \
    's/if isExported\(t\.obj\.Name\(\)\) \|\| t\.scope <= opts\.Unexported \{/if isExported(t.obj.Name()) || t.scope == scope.Private {/' \
    "${t_internal[@]}"
control "a pass that cannot read every file judges surplus" internal/surplus.go \
    's/\tif !c\.surplusSeesEveryFile\(pass\) \{/\tif false \&\& !c.surplusSeesEveryFile(pass) {/' \
    "${t_internal[@]}"
control "the narrowing may leave the directive binding nothing" internal/surplus.go \
    's/fixed := boundAfter\[pos\] \|\| !boundBefore\[pos\] && !reworded\[pos\]/fixed := true/' \
    "${t_internal[@]}"
control "a narrowing that rewords the unused report is offered" internal/surplus.go \
    's/fixed := boundAfter\[pos\] \|\| !boundBefore\[pos\] && !reworded\[pos\]/fixed := boundAfter[pos] || !boundBefore[pos]/' \
    "${t_internal[@]}"
# The rename guards (safeToRename, selectionsFree, renameFix). Pkg.Scope().Lookup
# and types.Universe.Lookup have no control: the lookup at the declaration's own
# ident finds the same names, so dropping either changes no verdict.
control "the lookup at each ident of the declaration is dropped" internal/rename.go \
    's/if _, obj := inner\.LookupParent\(newName, id\.Pos\(\)\); obj != nil \{/if _, obj := inner.LookupParent(newName, id.Pos()); false \&\& obj != nil {/' \
    "${t_internal[@]}"
control "an import in a file without a reference is not checked" internal/rename.go \
    's/if renameBoundByImport\(pass\.Pkg\.Scope\(\), newName\) \{/if false \&\& renameBoundByImport(pass.Pkg.Scope(), newName) {/' \
    "${t_internal[@]}"
control "a reference in a generated file is not checked" internal/rename.go \
    's/if rs\.usedOutside\(pass, c\)\[t\.obj\] \{/if false \&\& rs.usedOutside(pass, c)[t.obj] {/' \
    "${t_internal[@]}"
control "a directive in a file of the pass is not checked" internal/rename.go \
    's/if c\.linknamed\(pass\)\[t\.obj\.Name\(\)\] \{/if false \&\& c.linknamed(pass)[t.obj.Name()] {/' \
    "${t_internal[@]}"
control "a non-Go file is not checked" internal/rename.go \
    's/if c\.unseen\(pass\)\.nonGo \{/if false \&\& c.unseen(pass).nonGo {/' \
    "${t_internal[@]}"
control "an unseen test file is not checked" internal/rename.go \
    's/\tif u\.all \{\n\t\treturn false/\tif false \&\& u.all {\n\t\treturn false/' \
    "${t_internal[@]}"
control "an excluded file that spells the old name is not checked" internal/rename.go \
    's/return !u\.names\[t\.obj\.Name\(\)\] \&\& !u\.names\[newName\]/return !u.names[newName]/' \
    "${t_internal[@]}"
control "an excluded file that spells the new name is not checked" internal/rename.go \
    's/return !u\.names\[t\.obj\.Name\(\)\] \&\& !u\.names\[newName\] \&\&/return !u.names[t.obj.Name()] \&\&/' \
    "${t_internal[@]}"
control "a directive in an excluded file is not checked" internal/rename.go \
    's/ \&\& !u\.linknamed\[t\.obj\.Name\(\)\]\n/\n/' \
    "${t_internal[@]}"
control "a method's rename ignores an interface asking for the old name" internal/rename.go \
    's/if rs\.asked\[obj\.Name\(\)\] \|\| rs\.asked\[newName\] \|\| owner == nil/if rs.asked[newName] || owner == nil/' \
    "${t_rename_selections[@]}"
control "a method's rename ignores an interface asking for the new name" internal/rename.go \
    's/if rs\.asked\[obj\.Name\(\)\] \|\| rs\.asked\[newName\] \|\| owner == nil/if rs.asked[obj.Name()] || owner == nil/' \
    "${t_rename_selections[@]}"
control "a method's receiver is not asked for the new name" internal/rename.go \
    's/ \|\| owner == nil \|\| rs\.selects\(owner, pass\.Pkg, newName\) \{/ || owner == nil {/' \
    "${t_rename_selections[@]}"
control "the types that hold the member are not asked for the new name" internal/rename.go \
    's/\t\tif rs\.selects\(typ, pass\.Pkg, newName\) \{/\t\tif false \&\& rs.selects(typ, pass.Pkg, newName) {/' \
    "${t_rename_selections[@]}"
control "an embedded type's rename ignores an interface asking for the old name" internal/rename.go \
    's/if len\(holders\) > 0 \&\& rs\.asked\[obj\.Name\(\)\] \{/if false \&\& len(holders) > 0 \&\& rs.asked[obj.Name()] {/' \
    "${t_rename_selections[@]}"
control "a name another fix claimed is not checked" internal/rename.go \
    's/if rs\.reserved\[newName\] \{/if false \&\& rs.reserved[newName] {/' \
    "${t_internal[@]}"
control "a fix does not claim its name" internal/rename.go \
    's/\tc\.reserveForRename\(newName\)\n//' \
    "${t_internal[@]}"
# An ignore beside a file the pass cannot read (ignoreMayCrossUnseen,
# mayCrossUnseen, surplusBlindOnlyToExcluded). The owner's name is dropped with
# the literal holders: Sets.Literal holds the struct itself, so either alone
# changes no verdict.
control "a left-out file that writes the declaration's name keeps no ignore" internal/subject.go \
    's/\tif names\[t\.obj\.Name\(\)\] \{\n\t\treturn true\n\t\}\n//' \
    "${t_internal[@]}"
control "a left-out file that writes a field's type name keeps no ignore" internal/subject.go \
    's/\tif names\[t\.ownerObj\.Name\(\)\] \{\n\t\treturn true\n\t\}\n//; s/holders, _ := c\.typeSets\.Literal\(tn\.Type\(\)\)/var holders []types.Type/' \
    "${t_internal[@]}"
control "a left-out file that writes a container of a field's struct keeps no ignore" internal/subject.go \
    's/\t\t\tholders = append\(holders, elided\.\.\.\)/\t\t\t_ = elided/' \
    "${t_internal[@]}"
control "a left-out file keeps no ignore of surplus" internal/surplus.go \
    's/return len\(c\.unseen\(pass\)\.names\) > 0 && c\.surplusSeesAllButExcluded\(pass\)/return false/' \
    "${t_internal[@]}"
control "a left-out file keeps an ignore of a rule judged on the declaration" internal/ignore.go \
    's/\tif !s\.ig\.Covers\(rule\.Boundary\) \{\n\t\treturn false/\tif false \&\& !s.ig.Covers(rule.Boundary) {\n\t\treturn false/' \
    "${t_internal[@]}"
# declscope shrink's ignore in every build configuration (judge, usedOutside,
# neededWithoutConstrained, carrierRoots).
control "shrink keeps no ignore a left-out file may need" internal/shrink/shrink.go \
    's/\t\t\tif r\.neededWithoutConstrained\(c\) \{/\t\t\tif false \&\& r.neededWithoutConstrained(c) {/' \
    "${t_shrink[@]}"
control "shrink keeps the ignore of a declaration other than a member" internal/shrink/shrink.go \
    's/\tif !r\.usedImplicitly\(c\) \|\| r\.ev\.everywhere\[c\.key\] \{/\tif r.ev.everywhere[c.key] {/' \
    "${t_shrink[@]}"
control "shrink keeps an ignore beside a name every configuration reads" internal/shrink/shrink.go \
    's/\tif !r\.usedImplicitly\(c\) \|\| r\.ev\.everywhere\[c\.key\] \{/\tif !r.usedImplicitly(c) {/' \
    "${t_shrink[@]}"
control "shrink keeps an ignore where no constrained file reaches the package" internal/shrink/shrink.go \
    's/\t\tr\.constrainedNear\[path\] = near\n\t\}\n\treturn near\n/\t\tr.constrainedNear[path] = near\n\t}\n\treturn true\n/' \
    "${t_shrink[@]}"
control "shrink reads no pkg.Name in a left-out file" internal/shrink/shrink.go \
    's/func\(\) bool \{ return !c\.kind\.member\(\) && r\.exclusionsOf\(c\.pkg\)\.qualifies\(c\) \},/func() bool { return false },/' \
    "${t_shrink[@]}"
control "shrink reads no carrier in a left-out file" internal/shrink/shrink.go \
    's/ \|\| atScope && near\.writes\(p, obj\.Name\(\)\)/ || atScope \&\& false \&\& near.writes(p, obj.Name())/' \
    "${t_shrink[@]}"
# declscope shrink's verdict on one declaration (usedOutside, withheld, skip).
control "shrink reads no static interface satisfaction" internal/shrink/shrink.go \
    's/func\(\) bool \{ return ev\.satisfied\[key\] \},/func() bool { return false },/' \
    "${t_shrink[@]}"
control "shrink reads no value an importable package hands out" internal/shrink/shrink.go \
    's/func\(\) bool \{ return ev\.exposed\[key\] \},/func() bool { return false },/' \
    "${t_shrink[@]}"
control "shrink reads no escape into an interface" internal/shrink/shrink.go \
    's/\t\tfunc\(\) bool \{ return ev\.escaped\[key\] \},\n\t\tfunc\(\) bool \{ return c\.kind == kindMethod && ev\.escaped\[keyOf\(r\.mod\.Fset, c\.owner\)\] \},/\t\tfunc() bool { return false },/' \
    "${t_shrink[@]}"
control "shrink fixes what a left-out file of another package may use" internal/shrink/shrink.go \
    's/func\(\) bool \{ return r\.exclusionsOf\(c\.pkg\)\.mayUse\(c, r\.usedImplicitly\) \}/func() bool { return false }/' \
    "${t_shrink[@]}"
control "shrink fixes what a left-out file of its package names" internal/shrink/shrink.go \
    's/func\(\) bool \{ return r\.exclusionsOf\(c\.pkg\)\.ownWrites\(c\.obj\.Name\(\)\) \}/func() bool { return false }/' \
    "${t_shrink[@]}"
control "shrink fixes what a generated file names" internal/shrink/shrink.go \
    's/func\(\) bool \{ return r\.ev\.generated\[c\.key\] \}/func() bool { return false }/' \
    "${t_shrink[@]}"
control "shrink fixes what only external tests use" internal/shrink/shrink.go \
    's/v\.f\.TestOnly, v\.base = true, "external tests use it"/v.f.TestOnly = true/' \
    "${t_shrink[@]}"
control "shrink judges package main" internal/shrink/shrink.go \
    's/\tcase p\.Name == "main":\n\t\t\/\/ -buildmode=plugin looks exported symbols of main up by name\.\n\t\treturn "package main"\n//' \
    "${t_shrink[@]}"
control "shrink judges a package with non-Go files" internal/shrink/shrink.go \
    's/case len\(p\.OtherFiles\) > 0 \|\| slices\.ContainsFunc/case slices.ContainsFunc/' \
    "${t_shrink[@]}"
control "shrink renames onto a name the package declares" internal/shrink/rename.go \
    's/\t\tif !renamePackageFree\(variants, r\.ev\.sites\[c\.key\], newName\) \{/\t\tif false \&\& !renamePackageFree(variants, r.ev.sites[c.key], newName) {/' \
    "${t_shrink[@]}"
control "shrink renames onto a name the type declares" internal/shrink/rename.go \
    's/\t\tif !renameMemberFree\(r\.mod, facts, c, held, newName\) \{/\t\tif false \&\& !renameMemberFree(r.mod, facts, c, held, newName) {/' \
    "${t_shrink[@]}"
# declscope shrink's judgment of a package over two runs (settle, typesCarried,
# judgeSets, the claims): ShrinkClaim.Row.judge, ShrinkSettle's settle_closed and
# sets_stay_whole, and ShrinkClaim's rejected rules.
control "settling marks no type an API used outside carries" internal/shrink/shrink.go \
    's/\t\t\tcase carried\[v\.c\.key\]:/\t\t\tcase false \&\& carried[v.c.key]:/' \
    "${t_shrink_judge[@]}"
control "settling keeps no type an export that keeps its name hands out" internal/shrink/shrink.go \
    's/\t\t\tcase kept\[v\.c\.key\] && v\.fixable\(\):/\t\t\tcase false \&\& kept[v.c.key] \&\& v.fixable():/' \
    "${t_shrink_judge[@]}"
control "settling leaves a value of a used type fixed" internal/shrink/shrink.go \
    's/\t\t\tcase byKey\[keyOf\(r\.mod\.Fset, v\.c\.set\.typ\)\]\.used:/\t\t\tcase false \&\& byKey[keyOf(r.mod.Fset, v.c.set.typ)].used:/' \
    "${t_shrink_judge[@]}"
control "settling splits a const set" internal/shrink/shrink.go \
    's/\t\t\tcase held\[v\.c\.set\] && v\.fixable\(\):/\t\t\tcase false \&\& held[v.c.set] \&\& v.fixable():/' \
    "${t_shrink_judge[@]}"
control "settling follows a member the run unexports" internal/shrink/shrink.go \
    's/follow := func\(o types\.Object\) bool \{ return !fixed\[keyOf\(fset, o\)\] \}/follow := func(o types.Object) bool { return true }/' \
    "${t_shrink_judge[@]}"
control "settling counts a fixed root as keeping its name" internal/shrink/shrink.go \
    's/\t\tcase fixed\[keyOf\(fset, root\.obj\)\]:/\t\tcase false \&\& fixed[keyOf(fset, root.obj)]:/' \
    "${t_shrink_judge[@]}"
control "the claims never release a loser" internal/shrink/shrink.go \
    's/\t\t\treturn v\.lost && !first\[v\] && claims\.free\(v\.plan\)/\t\t\treturn false \&\& v.lost \&\& !first[v] \&\& claims.free(v.plan)/' \
    "${t_shrink_judge[@]}"
control "a released loser claims in place" internal/shrink/shrink.go \
    's/range slices\.Concat\(verdictsFirst\(vs, first, true\), verdictsFirst\(vs, first, false\)\)/range vs/' \
    "${t_shrink_judge[@]}"
control "a withheld fix whose name a fix takes reads as kept" internal/shrink/shrink.go \
    's/\t\t\tif v\.f\.Withheld != "" && !claims\.free\(v\.plan\) \{/\t\t\tif false \&\& v.f.Withheld != "" \&\& !claims.free(v.plan) {/' \
    "${t_shrink_judge[@]}"
control "settling merges const blocks of one type" internal/shrink/shrink.go \
    's/held := map\[\*constSet\]bool\{\}(.*?)held\[v\.c\.set\] = true(.*?)case held\[v\.c\.set\] && v\.fixable\(\):/held := map[*types.TypeName]bool{}$1held[v.c.set.typ] = true$2case held[v.c.set.typ] \&\& v.fixable():/s' \
    "${t_shrink_judge[@]}"
control "shrink checks no member claims" internal/shrink/rename.go \
    's/\t\tif slices\.ContainsFunc\(plan\.member\.holds, func\(t renameTyped\) bool \{ return at\[t\] \}\) \{/\t\tif false \&\& slices.ContainsFunc(plan.member.holds, func(t renameTyped) bool { return at[t] }) {/' \
    "${t_shrink_judge[@]}"
control "shrink records losing claims too" internal/shrink/rename.go \
    's/if !claims\.free\(plan\) \{\n\t\treturn false\n\t\}(.*?)return true/ok := claims.free(plan)$1return ok/s' \
    "${t_shrink_judge[@]}"
# What Main.lean prints of these tables.
control --lean "the Lean table prints the second run as the first" proof/Main.lean \
    's/\("second", Json\.arr \(s₂\.map/("second", Json.arr (s₁.map/' \
    "${t_shrink_judge[@]}"
# The guards, in the Lean port.
control "the Lean port drops graph edges in walk" proof/Declscope/ShrinkSettle.lean \
    's/S b \|\| \(R b && !U b\) \|\|\n    \(\(List\.range P\.length\)\.any fun a =>\n      S a && \(P\[a\]\?\.map \(·\.edges\.contains b\)\)\.getD false\) && \(P\.isType b \|\| !U b\)/S b || (R b \&\& !U b)/' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port splits a const set" proof/Declscope/ShrinkSettle.lean \
    's/\(P\.isType s\.typ && out s\.typ\) \|\|\n        \(List\.range P\.length\)\.any fun e =>\n          e != c && \(P\[e\]\?\.map fun d\x27 => d\x27\.set\.any \(·\.id == s\.id\)\)\.getD false && !U e/(P.isType s.typ \&\& out s.typ)/' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port merges distinct const blocks of one type" proof/Declscope/ShrinkSettle.lean \
    's/d\x27\.set\.any \(·\.id == s\.id\)/d\x27.set.any (·.typ == s.typ)/' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port releases a loser twice" proof/Declscope/ShrinkClaim.lean \
    's/fun i => s\.lost i && !s\.first i && free n clash \(getAt FL\) i with/fun i => s.lost i \&\& free n clash (getAt FL) i with/' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port lets a fix keep a claimed name" proof/Declscope/ShrinkClaim.lean \
    's/else if claimed\.any \(fun j => clash j i\) then \(claimed, i :: lostNow\)/else if false \&\& claimed.any (fun j => clash j i) then (claimed, i :: lostNow)/' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port records losing claims too" proof/Declscope/ShrinkClaim.lean \
    's/else if claimed\.any \(fun j => clash j i\) then \(claimed, i :: lostNow\)/else if claimed.any (fun j => clash j i) then (i :: claimed, i :: lostNow)/' \
    bash -c 'cd proof && lake build Declscope'
# The whole analyzer on generated packages (whole_test.go): the counts
# collect.go hands the naming rule, what a test file may change (the #443
# shape at its source), and what report composes.
control "collect counts a test file's namespace without the test files" internal/collect.go \
    's/\t\tif !fi\.isTest\(\) \{\n\t\t\tseen\[/\t\tif true || !fi.isTest() {\n\t\t\tseen[/' \
    "${t_internal[@]}"
control "collect counts a file that declares nothing" internal/collect.go \
    's/\t\tif !fi\.declaresSomething\(\) \{/\t\tif false \&\& !fi.declaresSomething() {/' \
    "${t_internal[@]}"
control "collect counts no test file with the test files" internal/collect.go \
    's/\t\tseenWithTests\[fi\.key\(\)\] = true\n\t\tif !fi\.isTest\(\) \{\n\t\t\tseen\[fi\.key\(\)\] = true\n/\t\tif !fi.isTest() {\n\t\t\tseen[fi.key()] = true\n\t\t\tseenWithTests[fi.key()] = true\n/' \
    "${t_internal[@]}"
control "the report widens a type whose fix is withheld" internal/report.go \
    's/\t\t\tif f\.widens\(t\) \{/\t\t\tif f.rule == rule.Boundary \&\& t.kind == kindType {/' \
    "${t_internal[@]}"
# //declscope:shared(test) (#471).
control "shared(test) admits non-test uses" internal/scope/scope.go \
    's/\tcase SharedTest:\n\t\treturn u\.SameNamespace \|\| u\.Test\n/\tcase SharedTest:\n\t\treturn true\n/' \
    "${t_sharedtest[@]}"
control "the non-test variant reads shared(test) as shared" internal/finding.go \
    's/\tif c\.boundaryFindingFires\(opts, t\) \{\n\t\tout = append/\tif c.boundaryFindingFires(opts, t) \&\& !(t.scope == scope.SharedTest \&\& c.unseen(pass).all) {\n\t\tout = append/' \
    "${t_sharedtest[@]}"
control "the boundary fix inserts shared for a test-only use" internal/finding.go \
    's/\tto := c\.crossingsNeed\(t\)\n/\tto := scope.Shared\n/' \
    "${t_sharedtest[@]}"
control "surplus leaves a test-only shared alone" internal/surplus.go \
    's/\treturn t\.narrowest\(uses\.\.\.\)\n\}/\tif n := t.narrowest(uses...); n != scope.SharedTest {\n\t\treturn n\n\t}\n\treturn scope.Shared\n}/' \
    "${t_sharedtest[@]}"
control "the fix overwrites an own shared(test)" internal/finding.go \
    's/\tcase t\.enclosed\(\) && t\.scope == scope\.SharedTest:\n\t\treturn scope\.Shared, c\.boundaryFindingEnclosedFixOffered/\tcase t.scope == scope.SharedTest:\n\t\treturn scope.Shared, c.boundaryFindingEnclosedFixOffered/' \
    "${t_sharedtest[@]}"
control "tests are decided by namespace instead of file name" internal/subject.go \
    's/return scope\.Use\{Test: r\.file\.isTest\(\),/return scope.Use{Test: strings.HasPrefix(r.file.ns, "test"),/' \
    "${t_sharedtest[@]}"
control "test → test uses are admitted" internal/subject.go \
    's/\t\tif !t\.scope\.Admits\(useOf\(t, r\)\) \{/\t\tif !t.scope.Admits(useOf(t, r)) \&\& !(t.file.isTest() \&\& r.file.isTest()) {/' \
    "${t_sharedtest[@]}"
control "a test file's declaration is fixed with shared(test)" internal/subject.go \
    's/\tif s == scope\.SharedTest && t\.file\.isTest\(\) \{/\tif false \&\& s == scope.SharedTest \&\& t.file.isTest() {/' \
    "${t_sharedtest[@]}"
control "shared(test) is accepted in a test file" internal/directive/directive.go \
    's/\t\tif d\.test && s == scope\.SharedTest \{/\t\tif false \&\& d.test \&\& s == scope.SharedTest {/; s/\t\t\tif test && keyword == scope\.SharedTest\.String\(\) \{/\t\t\tif false \&\& test \&\& keyword == scope.SharedTest.String() {/' \
    "${t_sharedtest[@]}"
control "a spacing variant is accepted" internal/directive/directive.go \
    's/\(!isScope \|\| !strings\.HasPrefix\(arg, "\("\)\)/(!isScope || !strings.HasPrefix(arg, "(") || arg == "(test)")/' \
    "${t_sharedtest[@]}"
control "an interface conversion counts from where the type is declared" internal/surplus.go \
    's/\t\tif tv\.IsType\(\) \{\n\t\t\tif i, ok := tv\.Type\.Underlying\(\)\.\(\*types\.Interface\); ok \{\n\t\t\t\tinterfaces = append\(interfaces, i\)\n\t\t\t\}\n\t\t\tcontinue\n\t\t\}\n//' \
    "${t_sharedtest[@]}"
control "a type's fix under an enclosing shared(test) narrows no member" internal/surplus.go \
    's/return !isExported\(t\.obj\.Name\(\)\) && t\.boundAt != boundAtDecl &&/return !isExported(t.obj.Name()) \&\& t.boundAt == boundAtDefault \&\&/' \
    "${t_sharedtest[@]}"
control "a silenced boundary report moves a declaration off shared(test)" internal/finding.go \
    's/\t\tif c\.ignoreWouldSilence\(t, rule\.Boundary\) \|\| /\t\tif false \&\& c.ignoreWouldSilence(t, rule.Boundary) || /' \
    "${t_sharedtest[@]}"
control "surplus counts a declaration as leaving shared(test) whether or not a fix moves it" internal/surplus.go \
    's/\tleaving := c\.surplusLeaving\(pass, opts\)\n\tfor pos, group := range groups \{/\tleaving := c.findingMovedOffSharedTest(func(t *target) bool { return s.needs(c, t) > scope.SharedTest })\n\tfor pos, group := range groups {/' \
    "${t_sharedtest[@]}"
control "the variant without the tests defers every fix under shared(test)" internal/finding.go \
    's/\tif c\.unseen\(pass\)\.all && \(t\.kind == kindType \|\| t\.contained\) \{/\tif c.unseen(pass).all {/' \
    "${t_sharedtest[@]}"
control "a declaration the boundary fix moves off shared(test) keeps it in surplus" internal/surplus.go \
    's/\t\t\tif leaving\[t\] \{\n\t\t\t\t\/\/ A member moves with its type/\t\t\tif false \&\& leaving[t] {\n\t\t\t\t\/\/ A member moves with its type/' \
    "${t_sharedtest[@]}"
}

# Count the controls this run takes, so that each line can say how far it is.
counting=true
controls
total=$ran
if [ "$total" -eq 0 ]; then
    echo "no control ran in shard $shard" >&2
    exit 2
fi
place=0 ran=0 counting=false
controls
while [ ${#running[@]} -gt 0 ]; do
    print_finished
    sleep 0.2
done
wait

echo
echo "== $total controls, in file order"
missed=0
for ((p = 1; p <= place; p++)); do
    [ -f "$work/$p" ] || continue
    while IFS= read -r line; do
        printf '%s  %s\n' "$(colored "${line%% *}")" "${line#* }"
    done <"$work/$p"
    if grep -qv '^caught ' "$work/$p"; then
        missed=$((missed + 1))
    fi
done
if [ "$missed" -ne 0 ]; then
    echo "$missed of $total controls not caught"
    exit 1
fi
echo "all $total controls caught"
