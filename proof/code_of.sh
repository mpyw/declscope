# Shared helper sourced by verify.sh and theorems.sh.
# Prints a Lean file (or stdin) with its comments, character literals, and
# string / raw-string contents blanked while preserving line numbers, so prose
# or literals never confuse banned-construct or theorem scanners.
code_of() {
    perl -0777 -ne '
        my ($out, $depth, $i, $n) = ("", 0, 0, length);
        while ($i < $n) {
            my $two = substr($_, $i, 2);
            my $c = substr($_, $i, 1);
            if ($depth == 0 && $two eq "--") {
                my $j = index($_, "\n", $i);
                $j = $n if $j < 0;
                $out .= " " x ($j - $i);
                $i = $j;
            } elsif ($two eq "/-") {
                $depth++;
                $out .= "  ";
                $i += 2;
            } elsif ($depth > 0 && $two eq "-/") {
                $depth--;
                $out .= "  ";
                $i += 2;
            } elsif ($depth == 0 && $c eq "r" && ($i == 0 || substr($_, $i - 1, 1) !~ /[\w.\x27]/) && substr($_, $i) =~ /^r(#*)"/) {
                my $close = "\"" . $1;
                my $j = index($_, $close, $i + 2 + length $1);
                $j = $n if $j < 0;
                (my $s = substr($_, $i, $j - $i)) =~ s/[^\n]/ /g;
                $out .= $s . (" " x length $close);
                $i = $j + length $close;
            } elsif ($depth == 0 && $c eq "\x27" && ($i == 0 || substr($_, $i - 1, 1) !~ /[\w.\x27]/) && substr($_, $i) =~ /^(\x27(?:\\.|[^\\\x27\n])\x27)/) {
                $out .= " " x length $1;
                $i += length $1;
            } elsif ($depth == 0 && $c eq "\"") {
                my $j = $i + 1;
                $j += substr($_, $j, 1) eq "\\" ? 2 : 1 while $j < $n && substr($_, $j, 1) ne "\"";
                (my $s = substr($_, $i + 1, $j - $i - 1)) =~ s/[^\n]/ /g;
                $out .= "\"$s\"";
                $i = $j + 1;
            } else {
                $out .= ($depth > 0 && $c ne "\n") ? " " : $c;
                $i++;
            }
        }
        print $out;' "$@"
}
