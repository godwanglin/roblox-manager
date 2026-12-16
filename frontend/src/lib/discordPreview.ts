export type Channel = { id: string; name: string; type: number; parent_id?: string; position?: number; accessVersion?: string };
export type Feature = "claim" | "live" | "welcome" | "goodbye" | "invite" | "boosters";
type Link = { channelId: string; enabled: boolean };
export type Connections = Record<Feature, Link> & { revision: number };
