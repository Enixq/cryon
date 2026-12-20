export namespace audiofetcher {

	export class AudioStream {
	    url: string;
	    format: string;
	    quality: string;
	    duration: number;

	    static createFrom(source: any = {}) {
	        return new AudioStream(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.format = source["format"];
	        this.quality = source["quality"];
	        this.duration = source["duration"];
	    }
	}

}

export namespace audiomuse {

	export class Capabilities {
	    baseUrl: string;
	    openapiUrl: string;
	    paths: string[];
	    hasFeatures: boolean;
	    hasSimilar: boolean;
	    hasSongPath: boolean;
	    hasHealth: boolean;

	    static createFrom(source: any = {}) {
	        return new Capabilities(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.baseUrl = source["baseUrl"];
	        this.openapiUrl = source["openapiUrl"];
	        this.paths = source["paths"];
	        this.hasFeatures = source["hasFeatures"];
	        this.hasSimilar = source["hasSimilar"];
	        this.hasSongPath = source["hasSongPath"];
	        this.hasHealth = source["hasHealth"];
	    }
	}

}

export namespace cloud {

	export class Account {
	    userId: string;
	    deviceId: string;
	    login: string;
	    email: string;
	    emailVerified: boolean;

	    static createFrom(source: any = {}) {
	        return new Account(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.userId = source["userId"];
	        this.deviceId = source["deviceId"];
	        this.login = source["login"];
	        this.email = source["email"];
	        this.emailVerified = source["emailVerified"];
	    }
	}
	export class ConnectTrack {
	    service: string;
	    trackId: string;
	    title: string;
	    coverUrl?: string;
	    artists: string[];
	    duration: number;

	    static createFrom(source: any = {}) {
	        return new ConnectTrack(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.service = source["service"];
	        this.trackId = source["trackId"];
	        this.title = source["title"];
	        this.coverUrl = source["coverUrl"];
	        this.artists = source["artists"];
	        this.duration = source["duration"];
	    }
	}
	export class ConnectSnapshot {
	    queue: ConnectTrack[];
	    index: number;
	    position: number;
	    playing: boolean;
	    volume: number;
	    shuffle: boolean;
	    repeat: string;

	    static createFrom(source: any = {}) {
	        return new ConnectSnapshot(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.queue = this.convertValues(source["queue"], ConnectTrack);
	        this.index = source["index"];
	        this.position = source["position"];
	        this.playing = source["playing"];
	        this.volume = source["volume"];
	        this.shuffle = source["shuffle"];
	        this.repeat = source["repeat"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ConnectArguments {
	    value: number;
	    snapshot?: ConnectSnapshot;

	    static createFrom(source: any = {}) {
	        return new ConnectArguments(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.value = source["value"];
	        this.snapshot = this.convertValues(source["snapshot"], ConnectSnapshot);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ConnectCommand {
	    id: string;
	    senderDeviceId: string;
	    targetDeviceId: string;
	    kind: string;
	    arguments: ConnectArguments;
	    status: string;
	    result: string;
	    ownerRevision: number;
	    // Go type: time
	    createdAt: any;
	    // Go type: time
	    expiresAt: any;
	    profileId?: string;

	    static createFrom(source: any = {}) {
	        return new ConnectCommand(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.senderDeviceId = source["senderDeviceId"];
	        this.targetDeviceId = source["targetDeviceId"];
	        this.kind = source["kind"];
	        this.arguments = this.convertValues(source["arguments"], ConnectArguments);
	        this.status = source["status"];
	        this.result = source["result"];
	        this.ownerRevision = source["ownerRevision"];
	        this.createdAt = this.convertValues(source["createdAt"], null);
	        this.expiresAt = this.convertValues(source["expiresAt"], null);
	        this.profileId = source["profileId"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ConnectDevice {
	    id: string;
	    name: string;
	    platform: string;
	    version: string;
	    online: boolean;
	    remoteEnabled: boolean;
	    // Go type: time
	    lastSeenAt: any;
	    capabilities: string[];
	    snapshot?: ConnectSnapshot;

	    static createFrom(source: any = {}) {
	        return new ConnectDevice(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.platform = source["platform"];
	        this.version = source["version"];
	        this.online = source["online"];
	        this.remoteEnabled = source["remoteEnabled"];
	        this.lastSeenAt = this.convertValues(source["lastSeenAt"], null);
	        this.capabilities = source["capabilities"];
	        this.snapshot = this.convertValues(source["snapshot"], ConnectSnapshot);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ConnectPresence {
	    deviceId: string;
	    ownerDeviceId: string;
	    ownerRevision: number;

	    static createFrom(source: any = {}) {
	        return new ConnectPresence(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.deviceId = source["deviceId"];
	        this.ownerDeviceId = source["ownerDeviceId"];
	        this.ownerRevision = source["ownerRevision"];
	    }
	}


}

export namespace core {

	export class APIResponse {
	    status: number;
	    body: string;

	    static createFrom(source: any = {}) {
	        return new APIResponse(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.body = source["body"];
	    }
	}
	export class AccountConnectionStatus {
	    service: string;
	    name: string;
	    oauthConfigured: boolean;
	    accountConnected: boolean;
	    canImportLibrary: boolean;
	    setupHint: string;

	    static createFrom(source: any = {}) {
	        return new AccountConnectionStatus(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.service = source["service"];
	        this.name = source["name"];
	        this.oauthConfigured = source["oauthConfigured"];
	        this.accountConnected = source["accountConnected"];
	        this.canImportLibrary = source["canImportLibrary"];
	        this.setupHint = source["setupHint"];
	    }
	}
	export class AudioMuseDiagnostics {
	    configured: boolean;
	    reachable: boolean;
	    health: boolean;
	    openapi: boolean;
	    state: string;
	    message: string;
	    capabilities?: audiomuse.Capabilities;

	    static createFrom(source: any = {}) {
	        return new AudioMuseDiagnostics(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.configured = source["configured"];
	        this.reachable = source["reachable"];
	        this.health = source["health"];
	        this.openapi = source["openapi"];
	        this.state = source["state"];
	        this.message = source["message"];
	        this.capabilities = this.convertValues(source["capabilities"], audiomuse.Capabilities);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CloudSyncStatus {
	    state: string;
	    pending: number;
	    lastSuccess: string;
	    message: string;

	    static createFrom(source: any = {}) {
	        return new CloudSyncStatus(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.pending = source["pending"];
	        this.lastSuccess = source["lastSuccess"];
	        this.message = source["message"];
	    }
	}
	export class DJConfig {
	    enabled: boolean;
	    provider: string;
	    model: string;
	    baseUrl: string;
	    apiKey?: string;
	    revision: number;
	    dailySegments: number;

	    static createFrom(source: any = {}) {
	        return new DJConfig(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.provider = source["provider"];
	        this.model = source["model"];
	        this.baseUrl = source["baseUrl"];
	        this.apiKey = source["apiKey"];
	        this.revision = source["revision"];
	        this.dailySegments = source["dailySegments"];
	    }
	}
	export class DJSearchStatus {
	    iteration: number;
	    unique: number;
	    accepted: number;
	    elapsedMs: number;
	    source: string;
	    query: string;
	    found: number;
	    state: string;

	    static createFrom(source: any = {}) {
	        return new DJSearchStatus(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.iteration = source["iteration"];
	        this.unique = source["unique"];
	        this.accepted = source["accepted"];
	        this.elapsedMs = source["elapsedMs"];
	        this.source = source["source"];
	        this.query = source["query"];
	        this.found = source["found"];
	        this.state = source["state"];
	    }
	}
	export class DJSourceDiagnostic {
	    unique: number;
	    original: number;
	    clean: number;
	    censored: number;
	    radioEdit: number;
	    unknown: number;
	    source: string;
	    enabled: boolean;
	    auth: string;
	    searchAttempted: boolean;
	    cached: number;
	    queries: number;
	    found: number;
	    matched: number;
	    playable: number;
	    unchecked: number;
	    chosen: number;
	    rejected: number;
	    reasons: Record<string, number>;
	    elapsedMs: number;
	    state: string;

	    static createFrom(source: any = {}) {
	        return new DJSourceDiagnostic(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.unique = source["unique"];
	        this.original = source["original"];
	        this.clean = source["clean"];
	        this.censored = source["censored"];
	        this.radioEdit = source["radioEdit"];
	        this.unknown = source["unknown"];
	        this.source = source["source"];
	        this.enabled = source["enabled"];
	        this.auth = source["auth"];
	        this.searchAttempted = source["searchAttempted"];
	        this.cached = source["cached"];
	        this.queries = source["queries"];
	        this.found = source["found"];
	        this.matched = source["matched"];
	        this.playable = source["playable"];
	        this.unchecked = source["unchecked"];
	        this.chosen = source["chosen"];
	        this.rejected = source["rejected"];
	        this.reasons = source["reasons"];
	        this.elapsedMs = source["elapsedMs"];
	        this.state = source["state"];
	    }
	}
	export class DJDiagnostic {
	    discoverySources?: recommendations.SourceDiagnostic[];
	    requested: number;
	    resolutionConsidered: number;
	    resolved: number;
	    rejections?: Record<string, number>;
	    seeds?: intelligence.TrackSummary[];
	    seedArtists?: string[];
	    sources?: DJSourceDiagnostic[];
	    strategySource: string;
	    llmCalls: number;
	    planFromCache: boolean;
	    engine?: string;
	    warning?: string;
	    requestDeadlineAt?: string;
	    tokens: number;
	    outcomes: intelligence.SearchOutcome[];
	    jobId: string;
	    resultId: string;
	    sessionId: string;
	    mode: string;
	    iteration: number;
	    configRevision: number;
	    stage: string;
	    error?: string;
	    found: number;
	    candidates: number;
	    localAdmitted: number;
	    aiSelected: number;
	    selected: number;
	    searches: DJSearchStatus[];
	    updatedAt: string;

	    static createFrom(source: any = {}) {
	        return new DJDiagnostic(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.discoverySources = this.convertValues(source["discoverySources"], recommendations.SourceDiagnostic);
	        this.requested = source["requested"];
	        this.resolutionConsidered = source["resolutionConsidered"];
	        this.resolved = source["resolved"];
	        this.rejections = source["rejections"];
	        this.seeds = this.convertValues(source["seeds"], intelligence.TrackSummary);
	        this.seedArtists = source["seedArtists"];
	        this.sources = this.convertValues(source["sources"], DJSourceDiagnostic);
	        this.strategySource = source["strategySource"];
	        this.llmCalls = source["llmCalls"];
	        this.planFromCache = source["planFromCache"];
	        this.engine = source["engine"];
	        this.warning = source["warning"];
	        this.requestDeadlineAt = source["requestDeadlineAt"];
	        this.tokens = source["tokens"];
	        this.outcomes = this.convertValues(source["outcomes"], intelligence.SearchOutcome);
	        this.jobId = source["jobId"];
	        this.resultId = source["resultId"];
	        this.sessionId = source["sessionId"];
	        this.mode = source["mode"];
	        this.iteration = source["iteration"];
	        this.configRevision = source["configRevision"];
	        this.stage = source["stage"];
	        this.error = source["error"];
	        this.found = source["found"];
	        this.candidates = source["candidates"];
	        this.localAdmitted = source["localAdmitted"];
	        this.aiSelected = source["aiSelected"];
	        this.selected = source["selected"];
	        this.searches = this.convertValues(source["searches"], DJSearchStatus);
	        this.updatedAt = source["updatedAt"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}


	export class DJStatus {
	    diagnostic: DJDiagnostic;
	    tokensToday: number;
	    usedToday: number;
	    events: Record<string, number>;
	    enabled: boolean;
	    configured: boolean;
	    provider: string;
	    model: string;
	    baseUrl: string;
	    dailySegments: number;
	    state: string;
	    prepared: number;
	    fallbacks: number;
	    updatedAt?: string;
	    trackCount: number;

	    static createFrom(source: any = {}) {
	        return new DJStatus(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.diagnostic = this.convertValues(source["diagnostic"], DJDiagnostic);
	        this.tokensToday = source["tokensToday"];
	        this.usedToday = source["usedToday"];
	        this.events = source["events"];
	        this.enabled = source["enabled"];
	        this.configured = source["configured"];
	        this.provider = source["provider"];
	        this.model = source["model"];
	        this.baseUrl = source["baseUrl"];
	        this.dailySegments = source["dailySegments"];
	        this.state = source["state"];
	        this.prepared = source["prepared"];
	        this.fallbacks = source["fallbacks"];
	        this.updatedAt = source["updatedAt"];
	        this.trackCount = source["trackCount"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FavoritesImportResult {
	    source: string;
	    found: number;
	    imported: number;
	    skipped: number;

	    static createFrom(source: any = {}) {
	        return new FavoritesImportResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = source["source"];
	        this.found = source["found"];
	        this.imported = source["imported"];
	        this.skipped = source["skipped"];
	    }
	}
	export class HistoryItem {
	    track: domain.Track;
	    playedAtMs: number;

	    static createFrom(source: any = {}) {
	        return new HistoryItem(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.track = this.convertValues(source["track"], domain.Track);
	        this.playedAtMs = source["playedAtMs"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class IntegrationSettings {
	    listenBrainzConfigured: boolean;
	    listenBrainzUser: string;
	    musicBrainzAutoEnrich: boolean;
	    musicBrainzUserAgent: string;
	    audioMuseEnabled: boolean;
	    audioMuseConfigured: boolean;
	    audioMuseUrl: string;
	    audioMuseFeaturesPath: string;
	    audioMuseSimilarPath: string;

	    static createFrom(source: any = {}) {
	        return new IntegrationSettings(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.listenBrainzConfigured = source["listenBrainzConfigured"];
	        this.listenBrainzUser = source["listenBrainzUser"];
	        this.musicBrainzAutoEnrich = source["musicBrainzAutoEnrich"];
	        this.musicBrainzUserAgent = source["musicBrainzUserAgent"];
	        this.audioMuseEnabled = source["audioMuseEnabled"];
	        this.audioMuseConfigured = source["audioMuseConfigured"];
	        this.audioMuseUrl = source["audioMuseUrl"];
	        this.audioMuseFeaturesPath = source["audioMuseFeaturesPath"];
	        this.audioMuseSimilarPath = source["audioMuseSimilarPath"];
	    }
	}
	export class SourceStatus {
	    id: string;
	    connected: boolean;
	    level: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new SourceStatus(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.connected = source["connected"];
	        this.level = source["level"];
	        this.error = source["error"];
	    }
	}
	export class IntelligenceDiagnostics {
	    checkedAt: string;
	    dj: DJStatus;
	    sources: SourceStatus[];
	    audioMuse: AudioMuseDiagnostics;

	    static createFrom(source: any = {}) {
	        return new IntelligenceDiagnostics(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.checkedAt = source["checkedAt"];
	        this.dj = this.convertValues(source["dj"], DJStatus);
	        this.sources = this.convertValues(source["sources"], SourceStatus);
	        this.audioMuse = this.convertValues(source["audioMuse"], AudioMuseDiagnostics);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PlaybackPreferences {
	    versions?: identity.VersionPreferences;
	    preferLocal: boolean;
	    preferExplicit: boolean;
	    officialOnly: boolean;
	    sourcePriority: Record<string, number>;

	    static createFrom(source: any = {}) {
	        return new PlaybackPreferences(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.versions = this.convertValues(source["versions"], identity.VersionPreferences);
	        this.preferLocal = source["preferLocal"];
	        this.preferExplicit = source["preferExplicit"];
	        this.officialOnly = source["officialOnly"];
	        this.sourcePriority = source["sourcePriority"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SavedCloudProfile {
	    id: string;
	    name: string;
	    guest: boolean;
	    hasSession: boolean;
	    active: boolean;

	    static createFrom(source: any = {}) {
	        return new SavedCloudProfile(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.guest = source["guest"];
	        this.hasSession = source["hasSession"];
	        this.active = source["active"];
	    }
	}

}

export namespace domain {

	export class Album {
	    id: string;
	    service: string;
	    title: string;
	    artist?: string;
	    year?: number;
	    releaseDate?: string;
	    artworkUrl?: string;
	    kind?: string;
	    trackCount?: number;
	    externalUrl?: string;

	    static createFrom(source: any = {}) {
	        return new Album(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.service = source["service"];
	        this.title = source["title"];
	        this.artist = source["artist"];
	        this.year = source["year"];
	        this.releaseDate = source["releaseDate"];
	        this.artworkUrl = source["artworkUrl"];
	        this.kind = source["kind"];
	        this.trackCount = source["trackCount"];
	        this.externalUrl = source["externalUrl"];
	    }
	}
	export class VersionAlternative {
	    id: string;
	    service: string;
	    title: string;
	    artists: string[];
	    album?: string;
	    releaseDate?: string;
	    isrc?: string;
	    durationMs?: number;
	    versionInfo: VersionInfo;
	    availability: string;
	    reason?: string;

	    static createFrom(source: any = {}) {
	        return new VersionAlternative(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.service = source["service"];
	        this.title = source["title"];
	        this.artists = source["artists"];
	        this.album = source["album"];
	        this.releaseDate = source["releaseDate"];
	        this.isrc = source["isrc"];
	        this.durationMs = source["durationMs"];
	        this.versionInfo = this.convertValues(source["versionInfo"], VersionInfo);
	        this.availability = source["availability"];
	        this.reason = source["reason"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class VersionInfo {
	    kind: string;
	    contentRating: string;
	    source?: string;
	    confidence: number;
	    evidence?: string;

	    static createFrom(source: any = {}) {
	        return new VersionInfo(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.contentRating = source["contentRating"];
	        this.source = source["source"];
	        this.confidence = source["confidence"];
	        this.evidence = source["evidence"];
	    }
	}
	export class Track {
	    versionInfo?: VersionInfo;
	    recordingMbid?: string;
	    artistMbids?: string[];
	    releaseMbid?: string;
	    releaseGroupMbid?: string;
	    sourceTitle?: string;
	    displayTitle?: string;
	    titleNormalizationSource?: string;
	    titleNormalizationConfidence?: number;
	    discoverySources?: string[];
	    playbackReason?: string;
	    alternatives?: VersionAlternative[];
	    recommendationId?: string;
	    djSessionId?: string;
	    djPlanId?: string;
	    forcedSource?: boolean;
	    recommendationReason?: string;
	    fromCache?: boolean;
	    id: string;
	    service: string;
	    title: string;
	    artists: string[];
	    album?: string;
	    releaseDate?: string;
	    genre?: string;
	    tags?: string[];
	    isrc?: string;
	    durationMs?: number;
	    playCount?: number;
	    quality?: string;
	    artworkUrl?: string;
	    externalUrl?: string;
	    playableKind: string;

	    static createFrom(source: any = {}) {
	        return new Track(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.versionInfo = this.convertValues(source["versionInfo"], VersionInfo);
	        this.recordingMbid = source["recordingMbid"];
	        this.artistMbids = source["artistMbids"];
	        this.releaseMbid = source["releaseMbid"];
	        this.releaseGroupMbid = source["releaseGroupMbid"];
	        this.sourceTitle = source["sourceTitle"];
	        this.displayTitle = source["displayTitle"];
	        this.titleNormalizationSource = source["titleNormalizationSource"];
	        this.titleNormalizationConfidence = source["titleNormalizationConfidence"];
	        this.discoverySources = source["discoverySources"];
	        this.playbackReason = source["playbackReason"];
	        this.alternatives = this.convertValues(source["alternatives"], VersionAlternative);
	        this.recommendationId = source["recommendationId"];
	        this.djSessionId = source["djSessionId"];
	        this.djPlanId = source["djPlanId"];
	        this.forcedSource = source["forcedSource"];
	        this.recommendationReason = source["recommendationReason"];
	        this.fromCache = source["fromCache"];
	        this.id = source["id"];
	        this.service = source["service"];
	        this.title = source["title"];
	        this.artists = source["artists"];
	        this.album = source["album"];
	        this.releaseDate = source["releaseDate"];
	        this.genre = source["genre"];
	        this.tags = source["tags"];
	        this.isrc = source["isrc"];
	        this.durationMs = source["durationMs"];
	        this.playCount = source["playCount"];
	        this.quality = source["quality"];
	        this.artworkUrl = source["artworkUrl"];
	        this.externalUrl = source["externalUrl"];
	        this.playableKind = source["playableKind"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ArtistInfo {
	    name: string;
	    service?: string;
	    artworkUrl?: string;
	    topTracks: Track[];
	    albums: Album[];
	    singles: Album[];
	    appearsOn: Album[];

	    static createFrom(source: any = {}) {
	        return new ArtistInfo(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.service = source["service"];
	        this.artworkUrl = source["artworkUrl"];
	        this.topTracks = this.convertValues(source["topTracks"], Track);
	        this.albums = this.convertValues(source["albums"], Album);
	        this.singles = this.convertValues(source["singles"], Album);
	        this.appearsOn = this.convertValues(source["appearsOn"], Album);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PlaybackCandidate {
	    checkedAt?: string;
	    checkElapsedMs?: number;
	    availabilityState?: string;
	    rejectionReason?: string;
	    id: string;
	    canonicalTrackId: string;
	    track: Track;
	    identityConfidence: number;
	    version: string;
	    explicit: boolean;
	    official: boolean;
	    availability: boolean;
	    sourcePriority: number;
	    selectionReason?: string;

	    static createFrom(source: any = {}) {
	        return new PlaybackCandidate(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.checkedAt = source["checkedAt"];
	        this.checkElapsedMs = source["checkElapsedMs"];
	        this.availabilityState = source["availabilityState"];
	        this.rejectionReason = source["rejectionReason"];
	        this.id = source["id"];
	        this.canonicalTrackId = source["canonicalTrackId"];
	        this.track = this.convertValues(source["track"], Track);
	        this.identityConfidence = source["identityConfidence"];
	        this.version = source["version"];
	        this.explicit = source["explicit"];
	        this.official = source["official"];
	        this.availability = source["availability"];
	        this.sourcePriority = source["sourcePriority"];
	        this.selectionReason = source["selectionReason"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Playlist {
	    id: string;
	    service: string;
	    name: string;
	    tracksTotal: number;
	    artworkUrl?: string;
	    externalUrl?: string;

	    static createFrom(source: any = {}) {
	        return new Playlist(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.service = source["service"];
	        this.name = source["name"];
	        this.tracksTotal = source["tracksTotal"];
	        this.artworkUrl = source["artworkUrl"];
	        this.externalUrl = source["externalUrl"];
	    }
	}

	export class UserPlaylist {
	    id: string;
	    title: string;
	    description: string;
	    trackCount: number;
	    createdAtMs?: number;
	    coverUrls?: string[];

	    static createFrom(source: any = {}) {
	        return new UserPlaylist(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.trackCount = source["trackCount"];
	        this.createdAtMs = source["createdAtMs"];
	        this.coverUrls = source["coverUrls"];
	    }
	}


}

export namespace identity {

	export class VersionPreferences {
	    preferOriginal: boolean;
	    explicitPolicy: string;
	    allowRadioEdits: boolean;
	    allowLive: boolean;
	    allowRemix: boolean;
	    allowOtherVariants: boolean;

	    static createFrom(source: any = {}) {
	        return new VersionPreferences(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.preferOriginal = source["preferOriginal"];
	        this.explicitPolicy = source["explicitPolicy"];
	        this.allowRadioEdits = source["allowRadioEdits"];
	        this.allowLive = source["allowLive"];
	        this.allowRemix = source["allowRemix"];
	        this.allowOtherVariants = source["allowOtherVariants"];
	    }
	}

}

export namespace intelligence {

	export class SearchOutcome {
	    iteration: number;
	    queries: string[];
	    found: number;
	    accepted: number;
	    reason: string;

	    static createFrom(source: any = {}) {
	        return new SearchOutcome(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.iteration = source["iteration"];
	        this.queries = source["queries"];
	        this.found = source["found"];
	        this.accepted = source["accepted"];
	        this.reason = source["reason"];
	    }
	}
	export class TrackSummary {
	    isrc?: string;
	    album?: string;
	    id: string;
	    title: string;
	    artists: string[];
	    tags: string[];
	    duration_ms: number;

	    static createFrom(source: any = {}) {
	        return new TrackSummary(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.isrc = source["isrc"];
	        this.album = source["album"];
	        this.id = source["id"];
	        this.title = source["title"];
	        this.artists = source["artists"];
	        this.tags = source["tags"];
	        this.duration_ms = source["duration_ms"];
	    }
	}

}

export namespace lyrics {

	export class Result {
	    synced: string;
	    plain: string;
	    instrumental: boolean;
	    found: boolean;
	    provider?: string;

	    static createFrom(source: any = {}) {
	        return new Result(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.synced = source["synced"];
	        this.plain = source["plain"];
	        this.instrumental = source["instrumental"];
	        this.found = source["found"];
	        this.provider = source["provider"];
	    }
	}

}

export namespace playback {

	export class Status {
	    backend: string;
	    available: boolean;
	    state: string;
	    trackId?: string;
	    positionS: number;
	    durationS: number;
	    volume: number;
	    eof: boolean;
	    message?: string;

	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.backend = source["backend"];
	        this.available = source["available"];
	        this.state = source["state"];
	        this.trackId = source["trackId"];
	        this.positionS = source["positionS"];
	        this.durationS = source["durationS"];
	        this.volume = source["volume"];
	        this.eof = source["eof"];
	        this.message = source["message"];
	    }
	}

}

export namespace profiles {

	export class Profile {
	    id: string;
	    name: string;
	    guest: boolean;
	    cloudUserId?: string;
	    cloudInstanceId?: string;
	    // Go type: time
	    createdAt: any;
	    // Go type: time
	    lastUsedAt: any;

	    static createFrom(source: any = {}) {
	        return new Profile(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.guest = source["guest"];
	        this.cloudUserId = source["cloudUserId"];
	        this.cloudInstanceId = source["cloudInstanceId"];
	        this.createdAt = this.convertValues(source["createdAt"], null);
	        this.lastUsedAt = this.convertValues(source["lastUsedAt"], null);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace recommendations {

	export class SourceDiagnostic {
	    rejections?: Record<string, number>;
	    used: boolean;
	    provider: string;
	    function: string;
	    queries: number;
	    unique: number;
	    original: number;
	    clean: number;
	    censored: number;
	    radioEdit: number;
	    unknown: number;
	    playable: number;
	    selected: number;
	    cached: number;
	    name: string;
	    candidates: number;
	    pages: number;
	    elapsedMs: number;
	    errors?: string[];

	    static createFrom(source: any = {}) {
	        return new SourceDiagnostic(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.rejections = source["rejections"];
	        this.used = source["used"];
	        this.provider = source["provider"];
	        this.function = source["function"];
	        this.queries = source["queries"];
	        this.unique = source["unique"];
	        this.original = source["original"];
	        this.clean = source["clean"];
	        this.censored = source["censored"];
	        this.radioEdit = source["radioEdit"];
	        this.unknown = source["unknown"];
	        this.playable = source["playable"];
	        this.selected = source["selected"];
	        this.cached = source["cached"];
	        this.name = source["name"];
	        this.candidates = source["candidates"];
	        this.pages = source["pages"];
	        this.elapsedMs = source["elapsedMs"];
	        this.errors = source["errors"];
	    }
	}

}

export namespace store {

	export class Account {
	    id: string;
	    login: string;
	    email: string;
	    isGuest: boolean;

	    static createFrom(source: any = {}) {
	        return new Account(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.login = source["login"];
	        this.email = source["email"];
	        this.isGuest = source["isGuest"];
	    }
	}
	export class Job {
	    id: string;
	    kind: string;
	    state: string;
	    priority: number;
	    payloadJson: string;
	    attempt: number;
	    maxAttempts: number;
	    progress: number;
	    message: string;
	    error?: string;
	    runAfterMs: number;
	    createdAtMs: number;
	    updatedAtMs: number;
	    startedAtMs?: number;
	    finishedAtMs?: number;

	    static createFrom(source: any = {}) {
	        return new Job(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.state = source["state"];
	        this.priority = source["priority"];
	        this.payloadJson = source["payloadJson"];
	        this.attempt = source["attempt"];
	        this.maxAttempts = source["maxAttempts"];
	        this.progress = source["progress"];
	        this.message = source["message"];
	        this.error = source["error"];
	        this.runAfterMs = source["runAfterMs"];
	        this.createdAtMs = source["createdAtMs"];
	        this.updatedAtMs = source["updatedAtMs"];
	        this.startedAtMs = source["startedAtMs"];
	        this.finishedAtMs = source["finishedAtMs"];
	    }
	}
	export class NotificationRow {
	    id: string;
	    kind: string;
	    title: string;
	    message: string;
	    createdAtMs: number;
	    read: boolean;

	    static createFrom(source: any = {}) {
	        return new NotificationRow(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.title = source["title"];
	        this.message = source["message"];
	        this.createdAtMs = source["createdAtMs"];
	        this.read = source["read"];
	    }
	}
	export class PlaylistTrackKey {
	    service: string;
	    trackId: string;

	    static createFrom(source: any = {}) {
	        return new PlaylistTrackKey(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.service = source["service"];
	        this.trackId = source["trackId"];
	    }
	}

}

