// @arcade/netsim：四種網路條件的共用測試套件（README）。
export { PROFILES, PROFILE_NAMES, resolveProfile, validateProfile } from './profiles';
export type { NetProfile, ProfileName } from './profiles';
export { Netsim } from './netsim';
export type { Connector, NetsimOptions, NetsimStats, Upstream, WsMessage } from './netsim';
export { mark, startSampler, stopSampler } from './sampler';
export type { Probe } from './sampler';
export {
  countJumps,
  countStalls,
  frameIntervals,
  percentile,
  perMinute,
  recoveryMs,
} from './metrics';
export type { Events, Sample, SampleValue } from './metrics';
export { MIN_RTO_MS, retransmitTimeout } from './shaper';
