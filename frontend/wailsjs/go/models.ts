export namespace main {
	
	export class KV {
	    label: string;
	    value: string;
	
	    static createFrom(source: any = {}) {
	        return new KV(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.value = source["value"];
	    }
	}
	export class BackupInfo {
	    hasBackup: boolean;
	    items: KV[];
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new BackupInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hasBackup = source["hasBackup"];
	        this.items = this.convertValues(source["items"], KV);
	        this.path = source["path"];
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
	export class CheckItem {
	    id: string;
	    name: string;
	    status: string;
	    risk: string;
	    score: number;
	    maxScore: number;
	    current: string;
	    reason: string;
	    details: KV[];
	    fixable: boolean;
	    backed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CheckItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.status = source["status"];
	        this.risk = source["risk"];
	        this.score = source["score"];
	        this.maxScore = source["maxScore"];
	        this.current = source["current"];
	        this.reason = source["reason"];
	        this.details = this.convertValues(source["details"], KV);
	        this.fixable = source["fixable"];
	        this.backed = source["backed"];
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
	export class ClientProbe {
	    language: string;
	    languages: string[];
	    timeZone: string;
	    tzOffset: number;
	    webrtcIps: string[];
	    webrtcError: string;
	    webglVendor: string;
	    webglRenderer: string;
	    canvasHash: string;
	
	    static createFrom(source: any = {}) {
	        return new ClientProbe(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.language = source["language"];
	        this.languages = source["languages"];
	        this.timeZone = source["timeZone"];
	        this.tzOffset = source["tzOffset"];
	        this.webrtcIps = source["webrtcIps"];
	        this.webrtcError = source["webrtcError"];
	        this.webglVendor = source["webglVendor"];
	        this.webglRenderer = source["webglRenderer"];
	        this.canvasHash = source["canvasHash"];
	    }
	}
	export class IPInfo {
	    ip: string;
	    country: string;
	    countryCode: string;
	    region: string;
	    city: string;
	    timezone: string;
	    isp: string;
	    org: string;
	    as: string;
	    hosting: boolean;
	    proxy: boolean;
	    mobile: boolean;
	
	    static createFrom(source: any = {}) {
	        return new IPInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ip = source["ip"];
	        this.country = source["country"];
	        this.countryCode = source["countryCode"];
	        this.region = source["region"];
	        this.city = source["city"];
	        this.timezone = source["timezone"];
	        this.isp = source["isp"];
	        this.org = source["org"];
	        this.as = source["as"];
	        this.hosting = source["hosting"];
	        this.proxy = source["proxy"];
	        this.mobile = source["mobile"];
	    }
	}
	
	export class Report {
	    score: number;
	    items: CheckItem[];
	    ip?: IPInfo;
	    proxy: string;
	    platform: string;
	    isAdmin: boolean;
	    needAdminRelaunch: boolean;
	    hasBackup: boolean;
	    checkedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new Report(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.score = source["score"];
	        this.items = this.convertValues(source["items"], CheckItem);
	        this.ip = this.convertValues(source["ip"], IPInfo);
	        this.proxy = source["proxy"];
	        this.platform = source["platform"];
	        this.isAdmin = source["isAdmin"];
	        this.needAdminRelaunch = source["needAdminRelaunch"];
	        this.hasBackup = source["hasBackup"];
	        this.checkedAt = source["checkedAt"];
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

