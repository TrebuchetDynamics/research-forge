# What does it mean to put a large mass in superposition?

**First ask what moved.** In a matter-wave interferometer the mass belongs to the particle passing through the instrument. In a vibrating crystal the quoted effective mass describes a particular pattern of motion. Converting the units alone cannot tell you which experiment separated the positions of a heavier object farther.

## Compare the experiments

| Experiment | What the mass describes | Where to check |
| --- | --- | --- |
| Molecular beam | Individual molecules with masses above **25,000 Da** produced interference fringes. | [Fein et al., Nature Physics (2019), abstract](https://www.nature.com/articles/s41567-019-0663-9) |
| Sodium clusters | Figure 2a shows fringes for clusters with **mean mass 172 kDa**. The distribution spans 143–197 kDa. The mean and upper edge describe different things. | [Pedalino et al., Nature (2026), figure 2a and accompanying text](https://www.nature.com/articles/s41586-025-09917-9#Fig2) |
| Acoustic resonator | The reported **16.2 μg** is the effective mass of a vibration. In the two branches the atoms oscillate with opposite phases. | [Bild et al., Science (2023)](https://doi.org/10.1126/science.adf7553), [author manuscript, abstract and supplement B on lattice displacement](https://arxiv.org/abs/2211.00449) |

A vibrating crystal can have parts moving in different directions at the same instant. The oscillator model assigns an effective mass to the chosen displacement coordinate. The experiment therefore does not establish that a free 16.2 μg particle travelled along two paths. For a gravity-induced collapse question, the next step would be to reconstruct how the mass is distributed in each branch, how far it moves and how long coherence lasts. These masses alone give no collapse time.

## Recover a paper the batch missed

In the [first query](queries.txt), the term `25000 Da` looks specific. One hit was an astronomy tool called TA-DA. None of the [34 deduplicated records](results.md) carries the 2019 molecular paper's DOI. The low result limit and source failures leave the reason for the miss unresolved.

Try these checks from the repository root. The first looks for the resonator paper. The second checks for the molecular paper's exact DOI. Expect one title from the first command and no matching line from the second.

```sh
rforge history search "adf7553" --research-dir research/first-searches
grep -Fi '10.1038/s41567-019-0663-9' research/first-searches/quantum-mass/results.md
```

A separate title search on the web identified Fein's paper. With its DOI in hand, ResearchForge's `source_get` tool resolved the same title through Crossref and OpenAlex. Inspect the [saved lookup](fein-doi.json) offline. To repeat the lookup **online**, run the equivalent CLI command.

```sh
rforge --json paper 10.1038/s41567-019-0663-9
```

**Should the batch total change from 34 to 35?**

<details>
<summary>Check your answer</summary>

Keep 34 in the batch record. Cite the separately resolved paper in the report with its own discovery route. This lets another reader measure what the original queries found.

</details>

## Search record

[Five queries](queries.txt) × four sources at Standard depth, with three results requested per pair. The [manifest](manifest.json) records caps of 10 queries, 5 sources and 50 attempts. The batch used **20/50 attempts** and stopped at `completed`. Of 20 pairs, 15 succeeded, all 5 Semantic Scholar searches [hit rate limits](failures.jsonl) and 0 are pending. The search returned 42 records and retained 34 after deduplication. Coverage is partial, with 0 of 3 consecutive low-yield queries toward saturation.

Three separate one-call OpenAlex reference searches returned 25 edges each for [the oscillator](oscillator.json) (`W4366502730`), [sodium clusters](sodium.json) (`W7125252382`) and [a measure of macroscopicity](macroscopicity.json) (`W2040965095`). The sodium graph links to the macroscopicity paper. This comparison leaves open which experiment most tightly constrains any particular collapse model.

[Inspect provenance](provenance.json) · [Repeat the search](../README.md#repeat-a-search-with-live-sources) · [Back to the examples](../README.md)
