export namespace engine {
	
	export class TargetKeyJSON {
	    agentId: string;
	    componentId: string;
	    targetId: string;
	
	    static createFrom(source: any = {}) {
	        return new TargetKeyJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.agentId = source["agentId"];
	        this.componentId = source["componentId"];
	        this.targetId = source["targetId"];
	    }
	}
	export class CandidateJSON {
	    key: TargetKeyJSON;
	    agentName: string;
	    agentColor: string;
	    kind: string;
	    componentId: string;
	    targetId: string;
	    resolvedPath: string;
	    displayPath: string;
	    risk: string;
	    size: number;
	    files: number;
	    modTime: string;
	    ageBucket: string;
	    selected: boolean;
	    locked: boolean;
	    lockReason: string;
	    description: string;
	    runSafe: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CandidateJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = this.convertValues(source["key"], TargetKeyJSON);
	        this.agentName = source["agentName"];
	        this.agentColor = source["agentColor"];
	        this.kind = source["kind"];
	        this.componentId = source["componentId"];
	        this.targetId = source["targetId"];
	        this.resolvedPath = source["resolvedPath"];
	        this.displayPath = source["displayPath"];
	        this.risk = source["risk"];
	        this.size = source["size"];
	        this.files = source["files"];
	        this.modTime = source["modTime"];
	        this.ageBucket = source["ageBucket"];
	        this.selected = source["selected"];
	        this.locked = source["locked"];
	        this.lockReason = source["lockReason"];
	        this.description = source["description"];
	        this.runSafe = source["runSafe"];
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
	export class TotalsJSON {
	    candidates: number;
	    totalSize: number;
	    selectedSize: number;
	    guardedSize: number;
	    locked: number;
	    readErrors: number;
	
	    static createFrom(source: any = {}) {
	        return new TotalsJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.candidates = source["candidates"];
	        this.totalSize = source["totalSize"];
	        this.selectedSize = source["selectedSize"];
	        this.guardedSize = source["guardedSize"];
	        this.locked = source["locked"];
	        this.readErrors = source["readErrors"];
	    }
	}
	export class ScanJSON {
	    generatedAt: string;
	    note: string;
	    totals: TotalsJSON;
	    candidates: CandidateJSON[];
	    errors: string[];
	
	    static createFrom(source: any = {}) {
	        return new ScanJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.generatedAt = source["generatedAt"];
	        this.note = source["note"];
	        this.totals = this.convertValues(source["totals"], TotalsJSON);
	        this.candidates = this.convertValues(source["candidates"], CandidateJSON);
	        this.errors = source["errors"];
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
	export class StorageNode {
	    id: string;
	    name: string;
	    path: string;
	    size: number;
	    fileCount: number;
	    children: StorageNode[];
	    agent: string;
	    kind: string;
	    risk: string;
	    locked: boolean;
	
	    static createFrom(source: any = {}) {
	        return new StorageNode(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.path = source["path"];
	        this.size = source["size"];
	        this.fileCount = source["fileCount"];
	        this.children = this.convertValues(source["children"], StorageNode);
	        this.agent = source["agent"];
	        this.kind = source["kind"];
	        this.risk = source["risk"];
	        this.locked = source["locked"];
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

export namespace gui {
	
	export class SkipMsg {
	    path: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new SkipMsg(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.reason = source["reason"];
	    }
	}
	export class CleanResult {
	    dryRun: boolean;
	    note: string;
	    wouldMove?: number;
	    totalSize?: number;
	    moved?: number;
	    failed?: number;
	    reclaimed?: number;
	    recordId?: string;
	    trash?: string;
	    paths?: string[];
	    skipped?: SkipMsg[];
	
	    static createFrom(source: any = {}) {
	        return new CleanResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dryRun = source["dryRun"];
	        this.note = source["note"];
	        this.wouldMove = source["wouldMove"];
	        this.totalSize = source["totalSize"];
	        this.moved = source["moved"];
	        this.failed = source["failed"];
	        this.reclaimed = source["reclaimed"];
	        this.recordId = source["recordId"];
	        this.trash = source["trash"];
	        this.paths = source["paths"];
	        this.skipped = this.convertValues(source["skipped"], SkipMsg);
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
	export class HistoryRecord {
	    id: string;
	    at: string;
	    moved: number;
	    failed: number;
	    reclaimed: number;
	    reversible: boolean;
	    reversibleUntil: string;
	
	    static createFrom(source: any = {}) {
	        return new HistoryRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.at = source["at"];
	        this.moved = source["moved"];
	        this.failed = source["failed"];
	        this.reclaimed = source["reclaimed"];
	        this.reversible = source["reversible"];
	        this.reversibleUntil = source["reversibleUntil"];
	    }
	}
	export class HistoryResult {
	    records: HistoryRecord[];
	    count: number;
	
	    static createFrom(source: any = {}) {
	        return new HistoryResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.records = this.convertValues(source["records"], HistoryRecord);
	        this.count = source["count"];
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

