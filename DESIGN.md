---
name: "GlossTrainer Precision"
description: "Modern minimalist dual-theme design system for GlossTrainer in-game trainer portal, pairing crisp cobalt accents with calm neutral surfaces."
---

## Overview

GlossTrainer Precision is built for PC gamers and modding enthusiasts who value clarity, speed, and trust over noisy gaming clichés. The brand personality is **clean, technical, and approachable**—reflecting an open-source in-game trainer built by an independent creator (小莫).

The design style is **Modern Minimalism** with **Tonal Layering** and **Low-Contrast Outlines**. It supports both **Light Mode** (default crisp studio canvas) and **Dark Mode** (low-glare deep slate for late-night gaming sessions), ensuring high legibility and effortless switching without visual clutter.

## Colors

The palette centers on a decisive **Cobalt Blue** primary (`#004AC6` in light mode, `#B4C5FF` in dark mode) that signals reliability and action, supported by cool slate neutrals and a restrained warm amber-terracotta tertiary accent for special highlights.

- **Primary:** Used for primary download CTAs, active navigation indicators, and key interactive states.
- **Surface & Surface Containers:** Form a clear tonal hierarchy (`surface` → `surface-container-low` → `surface-container` → `surface-container-high`) to separate sections and cards without heavy drop shadows.
- **Outline & Outline Variant:** Provide crisp `1px` structural borders for cards, inputs, and theme-switchable controls.

```yaml
colors:
  primary: "#004AC6"
  brand-cobalt: "#2563EB"
  light:
    primary: "#004AC6"
    on-primary: "#FFFFFF"
    primary-container: "#2563EB"
    on-primary-container: "#EEEFFF"
    secondary: "#495C95"
    on-secondary: "#FFFFFF"
    secondary-container: "#ACBFFF"
    on-secondary-container: "#394C84"
    tertiary: "#943700"
    on-tertiary: "#FFFFFF"
    tertiary-container: "#BC4800"
    on-tertiary-container: "#FFEDE6"
    error: "#BA1A1A"
    on-error: "#FFFFFF"
    error-container: "#FFDAD6"
    on-error-container: "#93000A"
    background: "#FAF8FF"
    on-background: "#191B23"
    surface: "#FAF8FF"
    surface-dim: "#D9D9E5"
    surface-bright: "#FAF8FF"
    surface-container-lowest: "#FFFFFF"
    surface-container-low: "#F3F3FE"
    surface-container: "#EDEDF9"
    surface-container-high: "#E7E7F3"
    surface-container-highest: "#E1E2ED"
    on-surface: "#191B23"
    surface-variant: "#DFE1F4"
    on-surface-variant: "#434655"
    outline: "#737686"
    outline-variant: "#C3C6D7"
    inverse-surface: "#2E3039"
    inverse-on-surface: "#F0F0FB"
    inverse-primary: "#B4C5FF"
  dark:
    primary: "#B4C5FF"
    on-primary: "#002A78"
    primary-container: "#2563EB"
    on-primary-container: "#EEEFFF"
    secondary: "#B4C5FF"
    on-secondary: "#182D63"
    secondary-container: "#33467E"
    on-secondary-container: "#A4B6F5"
    tertiary: "#FFB596"
    on-tertiary: "#581E00"
    tertiary-container: "#BC4800"
    on-tertiary-container: "#FFEDE6"
    error: "#FFB4AB"
    on-error: "#690005"
    error-container: "#93000A"
    on-error-container: "#FFDAD6"
    background: "#11131B"
    on-background: "#E1E2ED"
    surface: "#11131B"
    surface-dim: "#11131B"
    surface-bright: "#373942"
    surface-container-lowest: "#0C0E16"
    surface-container-low: "#191B23"
    surface-container: "#1D1F27"
    surface-container-high: "#282A32"
    surface-container-highest: "#32343D"
    on-surface: "#E1E2ED"
    surface-variant: "#434655"
    on-surface-variant: "#C3C6D7"
    outline: "#8D90A0"
    outline-variant: "#434655"
    inverse-surface: "#E1E2ED"
    inverse-on-surface: "#2E3039"
    inverse-primary: "#0053DB"
```

## Typography

A three-role typographic pairing balances geometric precision with technical legibility: **Space Grotesk** for display and section headings, **Ubuntu** for clean body copy and UI controls, and **Space Mono** for version numbers, file sizes, hotkeys, and GitHub release tags. Chinese characters pair naturally with system sans-serif fallbacks while Latin numerals and technical identifiers retain crisp geometric proportions.

```yaml
typography:
  display-lg:
    fontFamily: "Space Grotesk"
    fontSize: 48px
    fontWeight: 700
    lineHeight: 56px
    letterSpacing: -0.5px
  display-lg-mobile:
    fontFamily: "Space Grotesk"
    fontSize: 32px
    fontWeight: 700
    lineHeight: 40px
    letterSpacing: -0.25px
  headline-lg:
    fontFamily: "Space Grotesk"
    fontSize: 32px
    fontWeight: 700
    lineHeight: 40px
    letterSpacing: -0.25px
  headline-md:
    fontFamily: "Space Grotesk"
    fontSize: 24px
    fontWeight: 600
    lineHeight: 32px
    letterSpacing: -0.15px
  title-lg:
    fontFamily: "Space Grotesk"
    fontSize: 20px
    fontWeight: 600
    lineHeight: 28px
    letterSpacing: 0px
  title-md:
    fontFamily: "Ubuntu"
    fontSize: 16px
    fontWeight: 600
    lineHeight: 24px
    letterSpacing: 0px
  body-lg:
    fontFamily: "Ubuntu"
    fontSize: 16px
    fontWeight: 400
    lineHeight: 26px
    letterSpacing: 0px
  body-md:
    fontFamily: "Ubuntu"
    fontSize: 14px
    fontWeight: 400
    lineHeight: 22px
    letterSpacing: 0px
  label-lg:
    fontFamily: "Ubuntu"
    fontSize: 14px
    fontWeight: 500
    lineHeight: 20px
    letterSpacing: 0.1px
  label-md:
    fontFamily: "Ubuntu"
    fontSize: 12px
    fontWeight: 500
    lineHeight: 16px
    letterSpacing: 0.2px
  mono-md:
    fontFamily: "Space Mono"
    fontSize: 13px
    fontWeight: 400
    lineHeight: 20px
    letterSpacing: 0px
```

## Layout & Spacing

The site uses a **Fixed-Max-Width Grid** (`1200px` max content width) on desktop with a 12-column CSS Grid and `24px` gutters, collapsing cleanly to a single-column fluid layout on mobile with `16px` page margins. A strict `4px` / `8px` spacing scale keeps cards, navigation, and section rhythms aligned.

```yaml
spacing:
  gutter-xs: 4px
  gutter-sm: 8px
  gutter-md: 16px
  gutter-lg: 24px
  gutter-xl: 32px
  section: 64px
  page-margin: 24px
```

## Elevation & Depth

Hierarchy relies on **Tonal Layering** and **Low-Contrast Outlines** rather than heavy shadows. Cards sit on `surface-container-lowest` (light) or `surface-container` (dark) with a `1px` `outline-variant` border. Hover states shift surface tone subtly (`surface-container-low` → `surface-container-high`) or highlight the border with `primary`. Avoid glassmorphism blur and heavy drop shadows.

## Shapes

Corners are crisp and modern without feeling overly bubbly: `8px` (`DEFAULT`) for buttons and badges, `12px` (`md`) for game trainer cards and author blocks, `16px` (`lg`) for hero showcase containers, and `9999px` (`full`) for theme toggle pills and status tags.

```yaml
rounded:
  sm: 4px
  DEFAULT: 8px
  md: 12px
  lg: 16px
  xl: 24px
  full: 9999px
```

## Motion & Micro-interaction

Interactions feel immediate and mechanical, matching a precision game utility. Button and card hover transitions complete within `120ms`, while theme switching and section reveals use a smooth `200ms` deceleration curve. Only `transform`, `opacity`, and color properties are animated.

| Interaction | Duration | Easing |
| --- | --- | --- |
| Button and card state changes | 120 ms | ease-out |
| Theme and surface changes | 200 ms | cubic-bezier(0.2, 0, 0, 1) |

## Voice & Content Strategy

- **Tone of voice:** Direct, helpful, and transparent—written in natural Simplified Chinese for primary UI copy, paired with concise English/technical terms (`GitHub Releases`, `v2.4.0`, `F1–F12`) where appropriate.
- **Action labels:** Use clear verb phrases (`浏览全部作品`, `前往下载`, `申请制作修改器`, `查看 GitHub`).
- **Numbers & Versions:** Format version tags with `Space Mono` and `tabular-nums` (e.g., `v1.4.2`, `18.4 MB`).

## Components

The navigation, buttons, version badges and work cards follow the four desktop and four mobile screens in the GlossTrainer Stitch project. The locally exported references and component examples are under `.stitch/designs/`.
