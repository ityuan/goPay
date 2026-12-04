package admin
import("context";"sync";"time")
type healthItem struct{Name string `json:"name"`;Status string `json:"status"`;DurationMS int64 `json:"duration_ms"`}
func(g *Gateway) healthOverview(ctx context.Context)any{
 names:=[]string{"system","merchant","channel","trade","ledger"};rows:=make([]healthItem,len(names)+1);rows[0]=healthItem{Name:"admin-api",Status:"READY"}
 var wg sync.WaitGroup
 for i,name:=range names{wg.Add(1);go func(i int,name string){defer wg.Done();started:=time.Now();item:=healthItem{Name:name,Status:"UNAVAILABLE"};client,ok:=g.Clients[name];if ok&&client.Conn!=nil{call,cancel:=context.WithTimeout(ctx,2*time.Second);defer cancel();var result map[string]string;if e:=client.Call(call,"health.ready",struct{}{},&result);e==nil&&result["status"]=="READY"{item.Status="READY"}};item.DurationMS=time.Since(started).Milliseconds();rows[i+1]=item}(i,name)}
 wg.Wait();return map[string]any{"checked_at":time.Now().UTC(),"items":rows,"scope":"RPC_DATABASE_READINESS"}
}
