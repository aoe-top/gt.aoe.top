# Catalog Source Notes

Checked on 2026-12-07 (Asia/Shanghai). The catalog contains all 11 published GitHub Release ZIP assets found for the three game modules in the official GlossMod/GlossTrainer repository at that time. `sizeBytes` is the ZIP asset's GitHub Release API `size`; `publishedAt` is the API's RFC3339 UTC timestamp; each release `url` points directly to that ZIP asset.

## Project and Release Sources

- Repository and author attribution (By: 小莫): https://github.com/GlossMod/GlossTrainer
- Public release metadata, tags, timestamps, package sizes, notes and direct assets: https://api.github.com/repos/GlossMod/GlossTrainer/releases?per_page=100
- Black Myth: Wukong module source and supported-build details: https://github.com/GlossMod/GlossTrainer/tree/master/BlackMythWukong
- Phantom Blade Zero module source and supported-build details: https://github.com/GlossMod/GlossTrainer/tree/master/PhantomBladeZero
- DnDG module source and supported game version: https://github.com/GlossMod/GlossTrainer/tree/master/DnDG
- Source code: https://github.com/GlossMod/GlossTrainer
- Feedback / bug reports: https://github.com/GlossMod/GlossTrainer/issues
- Commission / request a trainer: https://www.glossmod.com/commissions
- Author sponsorship: https://sponsor.aoe.top/
- Main license: https://github.com/GlossMod/GlossTrainer/blob/master/LICENSE

The DnDG README mentions a v0.1.4 Godot/GDScript prototype, but identifies it as a local historical prototype rather than a published GitHub release package. It is therefore not listed as a downloadable release.

## Game Identity and Media Sources

Game names, the original `genres` field, and store artwork came from the official Steam store API (`https://store.steampowered.com/api/appdetails?appids={id}&l=schinese&cc=cn`) and its `shared.akamai.steamstatic.com` CDN. Screenshots below are Steam's public store screenshots; they are downloaded into this repository so the seed does not depend on GitHub or Steam at runtime.

Original Steam genre values and displayed catalog categories:

- Black Myth: Wukong: `动作`, `冒险`, `角色扮演` -> `动作 RPG`.
- Phantom Blade Zero: `动作`, `角色扮演` -> `动作 RPG`.
- Dungeons & Degenerate Gamblers: `休闲`, `独立`, `角色扮演`, `策略` -> `策略卡牌`; `卡牌` is supported by the official game's title/store screenshots and GlossTrainer's documented card editing/preview features, while `策略` is the Steam genre value.

### Black Myth: Wukong (Steam app 2358720)

- Store: https://store.steampowered.com/app/2358720/
- `media/black-myth-wukong-cover.jpg`: https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/2358720/library_600x900_2x.jpg?t=1760601605
- `media/black-myth-wukong-1.jpg`: https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/2358720/ss_86c4b7462bba219a0d0b89931a35812b9f188976.1920x1080.jpg?t=1760601605
- `media/black-myth-wukong-2.jpg`: https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/2358720/ss_d9391ab31a4d15dddf7ba4949bfa44f5d9170580.1920x1080.jpg?t=1760601605
- `media/black-myth-wukong-3.jpg`: https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/2358720/ss_524a39da392ee83dde091033562bc719d46b5838.1920x1080.jpg?t=1760601605

### Phantom Blade Zero (Steam app 4115450)

- Store: https://store.steampowered.com/app/4115450/
- `media/phantom-blade-zero-cover.jpg`: https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/4115450/40b2044606b59e0cdd9fb89738895fea8a22067c/header_schinese.jpg?t=1793261976
- `media/phantom-blade-zero-1.jpg`: https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/4115450/b2ebc232d3d88eafa8546f65b90d8dc8d2ece0b4/ss_b2ebc232d3d88eafa8546f65b90d8dc8d2ece0b4.1920x1080.jpg?t=1793261976
- `media/phantom-blade-zero-2.jpg`: https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/4115450/53cc6faf8d70d29593495b2eaffc4c08761989ce/ss_53cc6faf8d70d29593495b2eaffc4c08761989ce.1920x1080.jpg?t=1793261976
- `media/phantom-blade-zero-3.jpg`: https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/4115450/b0e2a5cbc38c67ffa2264d4067a6dc26aff2d9c6/ss_b0e2a5cbc38c67ffa2264d4067a6dc26aff2d9c6.1920x1080.jpg?t=1793261976

### Dungeons & Degenerate Gamblers / 再来一张 (Steam app 2400510)

- Store: https://store.steampowered.com/app/2400510/
- `media/dungeons-degenerate-gamblers-cover.jpg`: https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/2400510/library_600x900_2x.jpg?t=1793807090
- `media/dungeons-degenerate-gamblers-1.jpg`: https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/2400510/ss_289d0725d87b3842dda0c245c57715914281061f.1920x1080.jpg?t=1793807090
- `media/dungeons-degenerate-gamblers-2.jpg`: https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/2400510/82783cd142dbc1ac5f957c7aa6c6c528d84e0e9d/ss_82783cd142dbc1ac5f957c7aa6c6c528d84e0e9d.1920x1080.jpg?t=1793807090
- `media/dungeons-degenerate-gamblers-3.jpg`: https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/2400510/fba11c6a166c510d7eaf0757551d382c5dc9cd88/ss_fba11c6a166c510d7eaf0757551d382c5dc9cd88.1920x1080.jpg?t=1793807090

## Data Judgments

- Categories in `catalog.json` are Chinese display values derived from Steam genres, not fields supplied by the GitHub project. The games, module names, supported builds, compatibility limits, features and install paths are drawn from project documentation.
- The Stitch concept drafts contain generated covers and mock screenshots, along with titles for games without published GlossTrainer releases. None of those draft images or sample titles were used in this catalog.
- The catalog intentionally does not claim that automated regression equals in-game validation. DnDG's release says ordinary-session reads/writes need further live testing; Phantom Blade Zero and Wukong each have their own documented validation limits.
