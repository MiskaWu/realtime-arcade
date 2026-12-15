// 追加流程播放的註冊表：依款式資料的 feature.kind 取實作（AGENTS.md「老虎機機制……策略介面加註冊表」）。
// 加一種流程是在 shared/domain.ts 的 Feature 加一個成員、加一個實作（介面在 ui/player.ts）與這裡的一列；
// 漏了這一列型別檢查就不過。
import type { Feature, TitleView } from '../shared/domain';
import { CascadePlayer } from './cascade';
import { Hive } from './hive';
import { Hold } from './hold';
import type { FeaturePlayer } from './player';

type ByKind = { [K in Feature['kind']]: Extract<Feature, { kind: K }> };
type Build<K extends Feature['kind']> = (
  t: TitleView,
  f: ByKind[K],
  still: () => boolean,
) => FeaturePlayer;

const PLAYERS: { readonly [K in Feature['kind']]: Build<K> } = {
  'hold-respin': (t, f, still) => new Hold(t, f, still),
  cascade: (t, f, still) => new CascadePlayer(t, f, still),
  meter: (t, f, still) => new Hive(t, f, still),
};

/** 這一款的追加流程播放；沒有追加流程是 null。 */
export function featurePlayer(t: TitleView, still: () => boolean): FeaturePlayer | null {
  const f = t.feature;
  if (f === undefined) return null;
  return build(t, f.kind, f, still);
}

/** kind 與參數一起泛型，聯集的每一種各自取自己那一列（直接寫 PLAYERS[f.kind](t, f) 時參數會被交集成 never）。 */
function build<K extends Feature['kind']>(
  t: TitleView,
  kind: K,
  f: ByKind[K],
  still: () => boolean,
): FeaturePlayer {
  return PLAYERS[kind](t, f, still);
}
