export namespace main {
	
	export class ConnConfig {
	    host: string;
	    port: number;
	    database: string;
	    user: string;
	    password: string;
	    sslMode: string;
	
	    static createFrom(source: any = {}) {
	        return new ConnConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.host = source["host"];
	        this.port = source["port"];
	        this.database = source["database"];
	        this.user = source["user"];
	        this.password = source["password"];
	        this.sslMode = source["sslMode"];
	    }
	}
	export class QueryResult {
	    columns: string[];
	    rows: any[][];
	    count: number;
	    elapsed: string;
	
	    static createFrom(source: any = {}) {
	        return new QueryResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.columns = source["columns"];
	        this.rows = source["rows"];
	        this.count = source["count"];
	        this.elapsed = source["elapsed"];
	    }
	}
	export class SavedConnection {
	    name: string;
	    driver: string;
	    host: string;
	    port: number;
	    database: string;
	    user: string;
	    sslMode: string;
	
	    static createFrom(source: any = {}) {
	        return new SavedConnection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.driver = source["driver"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.database = source["database"];
	        this.user = source["user"];
	        this.sslMode = source["sslMode"];
	    }
	}

}

