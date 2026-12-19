# What changed when DART hit Dimorphos?

**Dimorphos took about 33 minutes less to orbit Didymos.** The 2023 study measured a change in one orbit of the smaller asteroid around its companion. A second team used that change to estimate how much momentum the impact delivered. Their answer depends on what Dimorphos weighs.

## Trace two numbers to their sources

| Quantity | What the authors found | How to check it |
| --- | --- | --- |
| Change in orbital period | **−33.0 ± 1.0 minutes** at 3σ. The minus sign means a shorter period. | [Thomas et al., Nature (2023)](https://doi.org/10.1038/s41586-023-05805-2), [abstract, final paragraph](https://arxiv.org/abs/2303.02077). Two analyses used light curves and radar observations. |
| Momentum enhancement β | **3.61** with a 1σ interval of −0.25 and +0.19 around the estimate, assuming both bodies have densities of **2,400 kg/m³**. | [Cheng et al., Nature (2023)](https://doi.org/10.1038/s41586-023-05878-z), [abstract, last two paragraphs](https://arxiv.org/abs/2303.03464). The model accounts for recoil from material escaping after impact. |

Think of the impact throwing debris back toward the incoming spacecraft. The escaping material carries momentum away and the asteroid recoils. That helps explain why the asteroid can gain more momentum than the incoming spacecraft alone delivered.

**How sensitive is that estimate?** Cheng and colleagues varied the assumed density of Dimorphos from 1,500 to 3,300 kg/m³. Their expected β ranged from 2.2 to 4.9. That range answers a different question from the uncertainty around 3.61. Keep the density assumption beside the estimate whenever you use it. These are the original 2023 analyses. Updating them with later orbital solutions would require a separate check.

## Try it offline

From the repository root, look up the two DOI endings.

```sh
rforge history search "05805-2" --research-dir research/first-searches
rforge history search "05878-z" --research-dir research/first-searches
```

Find both titles in the [saved results](results.md). The [generated brief](brief.md) displays only 25 of the 34 records. Its first entry studies the spin of Didymos. Selecting that paper by position alone would answer a different question.

**Try changing one assumption.** If the density estimate changes tomorrow, which number above would you revisit first?

<details>
<summary>Check your answer</summary>

Revisit β. The impact model uses a mass inferred from density and volume. A different assumed density alone does not change the observed timing of the orbit.

</details>

## Search record

[Five queries](queries.txt) × four sources at Standard depth, with three results requested per pair. The [manifest](manifest.json) records caps of 10 queries, 5 sources and 50 attempts. The batch used **20/50 attempts** and stopped at `completed`. Of 20 pairs, 17 succeeded, 3 hit [Semantic Scholar rate limits](failures.jsonl) and 0 are pending. The search returned 50 records and retained 34 after deduplication. Coverage is partial, with 0 of 3 consecutive low-yield queries toward saturation.

Three separate one-call OpenAlex reference searches returned [25 edges for the period paper](period.json) (`W4322739110`), [25 for momentum](momentum.json) (`W4322732450`) and [25 for debris](ejecta.json) (`W4322732317`). The period command also passed `--max-records 8`. Its [receipt](provenance/runs/7583dde411ebbf1e3c1f9cc1f17d33d6.json) says 8 nodes, but the saved graph contains 26 nodes including the seed. Check the graph itself before relying on that limit in v0.2.3.

[Inspect provenance](provenance.json) · [Repeat the search](../README.md#repeat-a-search-with-live-sources) · [Next example](../thermal-diodes/report.md)
