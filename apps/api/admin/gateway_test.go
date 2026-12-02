package admin
import("testing";"github.com/ityuan/goPay/apps/rpc/system")
func TestRBAC(t *testing.T){
 i:=system.Identity{Permissions:[]string{"merchant:read","system:role:write"}}
 if !permitted(i,routes["merchant.list"])||permitted(i,routes["merchant.save"])||permitted(i,routes["role.save"]){t.Fatal("RBAC failed")}
 if !permitted(system.Identity{Root:true},routes["role.save"]){t.Fatal("root denied")}
 for _,a:=range []string{"quota.reserve","quota.confirm","quota.release","merchant.exists","authorize"}{if _,ok:=routes[a];ok{t.Fatal("internal action exposed",a)}}
}
