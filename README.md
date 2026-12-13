# nsgo (version TP MANET)

Lance la campagne AODV / OLSR sous ns-3 et produit les CSV et les graphes.

Prerequis : Go 1.24+, ns-3.44 (modules wifi, aodv, olsr, mobility, internet, applications), g++, cmake.

```bash

cd nsgo && go mod tidy && go build -o ../run-nsgo . && cd ..
./run-nsgo -ns3=/chemin/vers/ns-3 -test=nsgo/manet.test manet-aodv-olsr.cc
```

Le fichier .cc est copie automatiquement dans `scratch/`.
Options : `-speeds=0,5,10` `-runs=10` `-protocols=aodv,olsr` `-outdir=results`.
Sorties : `results/results.csv` (chaque simulation), `summary.csv` (moyennes et IC 95 %),
`olsr_timers.csv`, `charts/*.png`, `runs/*/` (journaux et series).

Observer les messages ou capturer en pcap (depuis la racine de ns-3) :

```bash
mkdir -p /tmp/obs
./ns3 run "manet-aodv-olsr --protocol=aodv --break=true --log=true --pcap=true --outdir=/tmp/obs"
```
