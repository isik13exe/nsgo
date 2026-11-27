# nsgo

Runs an ns-3 program over a set of parameters and charts the results.

Setup (go.mod has no dependency versions yet):

    go mod tidy        # fetches github.com/go-analyze/charts and golang.org/x/term
    go build -o nsgo .

ns-3 side: copy ns3/bouttleneck.cc into your ns-3 scratch/ directory.

Run from any directory (ns3 is taken from PATH, symlinks are followed; or pass -ns3=<path>):

    /path/to/nsgo scratch/bouttleneck -conf=/path/to/params.txt

Results go to <out>/<mode>/<label>/results.json; charts go to <out>/pictures/.
