---
title: "Release Schedule"
linkTitle: "Release Schedule"
weight: 4
description: >
  Release schedule and support policy
---

N42 Gateway follows a predictable release schedule, with two releases per year:

- **Odd versions** are released in the first half of July and receive support until the end of the following year, providing roughly 18 months of support.
- **Even versions** are released in the first half of January and receive 3 years of support. These are the project's Long-Term Support (LTS) releases.

This provides two upgrade paths: users who want to follow the latest development can use the shorter-lived releases, while users who prefer a more conservative upgrade cycle can stay on LTS releases.

The overlapping LTS support windows allow users to skip an LTS release and migrate directly to the next one.

```text
               2027        2028        2029        2030        2031        2032
           |-----------|-----------|-----------|-----------|-----------|-----------|
v0.18 LTS  |===================================|
v0.19            |-----------------|
v0.20 LTS              |===================================|
v0.21                        |-----------------|
v0.22 LTS                          |===================================|
v0.23                                    |-----------------|
v0.24 LTS                                      |===================================|
```

### Branch cut

The first beta is published about one month before the planned GA release. This is also when the release branch is cut.

After the branch cut, only bug fixes and security fixes are accepted into the release branch. New features and other development continue on the main branch and will be part of the next release.

### Patch releases

Patch releases are published as needed to address security issues and accumulated defects. Security fixes are prioritized, while other fixes are generally grouped into periodic patch releases.

Security issues affecting a release, including CVEs, will normally result in a patch release within two weeks of being confirmed to affect that release. Other fixes are generally released together, approximately every six weeks, whenever there are pending changes.

These time-frames are targets rather than guarantees. Actual timing may vary depending on the severity and complexity of the changes involved.

### Why this schedule?

Predictability helps users plan upgrades, allocate maintenance windows, and decide how frequently they want to follow the project's development.

The distinction between shorter-lived and LTS releases also gives users more flexibility: there is no need to follow every release to remain supported.

A predictable release cycle was also one of the recurring requests in our user survey, and this schedule reflects that feedback. If you have suggestions about the release process, support periods, or the project in general, please take a moment to fill out the [user survey](https://forms.gle/DG6UZiYCHnmjux2w5). Community feedback helps guide the project's priorities and future improvements.
