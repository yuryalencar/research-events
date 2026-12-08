# ReSEARCH Events

A platform that helps researchers discover academic conferences on a world map: where to go, when to submit, and which ones fit their research area. It links researchers to the official conference websites and never replaces them.

## Language

**Event**:
An academic conference, shown at a physical place with dates and **Deadlines**. For now every **Event** is a conference. Journals are out of scope and, if added later, will get their own structure.
_Avoid_: Conference, meeting

**Researcher**:
The primary audience: someone looking for **Events** to attend and submit papers to. Browsing is open to anyone, with no account.
_Avoid_: User, visitor

**Official website**:
The conference's own site, where the call for papers, registration, and all detail live. Every **Event** links to it; ReSEARCH Events never copies that content.
_Avoid_: Link, homepage

**Topic**:
A research area an **Event** belongs to, such as software engineering or security. An **Event** has one or more **Topics**, and filtering by a **Topic** matches any of them. An admin can add, rename or retire a **Topic**; a retired one stays on its existing **Events** but cannot be chosen for new ones.
_Avoid_: Domain, category, area, tag

**Full name**:
The long official name of an **Event**, such as "International Conference on Software Engineering - Research Track", shown beside its short name.
_Avoid_: Title, long name

**Note**:
A short plain-text remark about an **Event**'s **Deadlines**, such as "Abstract due January 15, all AoE". Once an admin edits it, later imports leave it alone.
_Avoid_: Comment, remark

**Summary**:
A short text of our own that says what an **Event** is about. It is a pointer to the **Official website**, never a copy of the call for papers.
_Avoid_: Description

**Tier**:
The CORE-style ranking of an **Event** (A*, A, B, C), or unranked when unknown.
_Avoid_: Rank, rating, level

**Source**:
An external dataset that **Imported events** are read from. A **Source** is a first-class concept, so new ones can be added without schema changes. The first one is se-deadlines.
_Avoid_: Provider, feed, scraper

**Imported event**:
An **Event** created automatically from a **Source** rather than by a person. Only conferences are imported; journals and workshops are skipped. Each **Source** row becomes one **Event**, and grouping rows into tracks is future work. When its data is clean it is published directly with an "imported" badge; when it is ambiguous it waits for admin review.
_Avoid_: Scraped event, auto event

**Submission**:
An **Event** proposed by a person through the public form, for events the **Sources** miss. It always waits for admin review before it is published.
_Avoid_: Request, proposal
