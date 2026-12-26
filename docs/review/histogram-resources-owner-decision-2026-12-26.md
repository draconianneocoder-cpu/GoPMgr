<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decision, 2026-12-26: which resources a large histogram draws

**Status:** decided by the maintainer on 2026-12-26 from three rated options.
**Scope:** a resource histogram generated from a schedule, on the screen
(KRN-05). It sets no memory budget and refuses no size.

| Subject | Decision |
| --- | --- |
| A very large histogram | The chart draws only the resources that the user chooses. All data stays saved |

**Not chosen:** refusing a histogram above a size, and combining days into
weeks, which hides an overload of one day.

The maintainer then wrote "Pick the highest quality solution". The implementer
read that as leaving the details open. These are the implementer's choices, not
owner decisions:

| Detail | Choice | Reason |
| --- | --- | --- |
| What counts as large | More than 20 resources. Up to 20, all are drawn as before | A usual team loses no bars |
| Drawn at first | The eight resources whose demand rises furthest above capacity on some day, then the others in their order | The palette has eight colors, and an overload is what the chart is read for |
| What is left out | Always named: how many are drawn, and how many of the others are above capacity on some day | Nothing is left out silently |
| The choice | Not stored; it starts again each time the chart is opened | The chart's config is how the generator finds the chart again, and generating replaces its data |
| Colors | A resource keeps its color while others come and go. Capacity lines are neutral and drawn over the bars | A capacity line had the second resource's color, and a bar hid it on the days it rose above it |
| Reports | A PDF still draws every resource | The decision is about the screen |
