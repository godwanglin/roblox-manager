export type Channel = { id: string; name: string; type: number; parent_id?: string; position?: number; accessVersion?: string };
export type Feature = "claim" | "live" | "welcome" | "goodbye" | "invite" | "boosters";
type Link = { channelId: string; enabled: boolean };
export type PanelLink = Link & { roleId: string; adminOnly: boolean; command: boolean; seconds: number };
export type Connections = Record<Feature, Link> & { revision: number; panel?: PanelLink; verifiedRoleId?: string };
