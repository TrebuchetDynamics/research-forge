# Is a thermal diode ratio of 1.21 bigger than 26%?

**A ratio of 1.21 means a 21% increase over the smaller value.** That puts the two numbers on a familiar scale. A fair device comparison still needs the same physical quantity and test conditions.

A thermal diode lets heat pass more easily in one direction. To test one, researchers swap the hot and cold ends and compare what happens. Two experiments illustrate why it pays to look up the definition before copying a number.

## Start with the denominator

**Reduced graphene oxide.** Yu-Feng Wang and colleagues measured the heater power needed to maintain the same temperature difference in opposite directions across a triangular sheet. Their equation (1) defines the ratio as `R = P₋ / P₊`, with the larger power on top. For the 60° sample, figure 2d gives **1.21 at 12.7 K** and **1.28 at 39.1 K** of temperature difference. [Scientific Reports (2012), equation 1 and figure 2](https://www.nature.com/articles/srep00523#Fig2).

With the smaller power as the baseline, the first result becomes `100 × (1.21 − 1) = 21%`. The same calculation gives 28% at the larger temperature difference. The abstract rounds the first temperature difference to 12 K. The results section supplies the more precise value.

**Suspended graphene.** Haidong Wang and colleagues compared **thermal conductivities** when they reversed heat flow. In samples with pores on one side, conductivity was about **26% higher** when heat travelled from the perforated region toward the intact region. The three samples averaged 28%, 26% and 25% individually. [Nature Communications (2017), figure 3 and discussion](https://www.nature.com/articles/ncomms15843#Fig3).

Using 21% puts the first measurement below 26%. Using 28% puts it above. Even the same sample can change position in a ranking when you change the temperature difference. A defensible comparison would also match the sample geometry, temperature range and measured quantity.

## Try it offline

```sh
rforge history search "srep00523" --research-dir research/first-searches
rforge history search "ncomms15843" --research-dir research/first-searches
```

The [complete list](results.md) includes both papers. The [brief](brief.md) omits the older one from its top 25. For another route, find `W2627093632` as a target in the [2024 graphene ribbon reference graph](ribbon.json). It points back to the 2017 experiment. The link is a lead to inspect.

**Try reversing the baseline.** If one direction takes 121 units of power and the other takes 100, how much *less* power does the second direction require relative to the first?

<details>
<summary>Check your answer</summary>

The difference is 21 units. Divide by 121 this time. The reduction is about 17.4%. These are illustrative units chosen to reproduce the ratio.

</details>

## Search record

[Five queries](queries.txt) × four sources at Standard depth, with three results requested per pair. The [manifest](manifest.json) records caps of 10 queries, 5 sources and 50 attempts. The batch used **20/50 attempts** and stopped at `completed`. Of 20 pairs, 16 succeeded, 4 hit [Semantic Scholar rate limits](failures.jsonl) and 0 are pending. The search returned 48 records and retained 42 after deduplication. Coverage is partial, with 0 of 3 consecutive low-yield queries toward saturation.

Three separate one-call OpenAlex reference searches returned [23 edges for the oxide sheet](oxide.json) (`W2015435409`), [25 for the monolayer](monolayer.json) (`W2627093632`) and [25 for the ribbon](ribbon.json) (`W4399418936`). The two primary experiments were selected to illustrate incompatible reporting conventions. This sample cannot identify the best thermal diode.

[Inspect provenance](provenance.json) · [Repeat the search](../README.md#repeat-a-search-with-live-sources) · [Next example](../quantum-mass/report.md)
