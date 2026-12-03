package admin
import("testing";"github.com/ityuan/goPay/apps/rpc/system")
func TestRBAC(t *testing.T){
 i:=system.Identity{Permissions:[]string{"merchant:read","system:role:write"}}
 if !permitted(i,routes["merchant.list"])||permitted(i,routes["merchant.save"])||permitted(i,routes["role.save"]){t.Fatal("RBAC failed")}
 if !permitted(system.Identity{Root:true},routes["role.save"]){t.Fatal("root denied")}
 for _,a:=range []string{"quota.reserve","quota.confirm","quota.release","merchant.exists","authorize"}{if _,ok:=routes[a];ok{t.Fatal("internal action exposed",a)}}
}

func TestReconciliationRBACAndTrustedOperatorInjection(t *testing.T) {
	i:=system.Identity{ID:42,Permissions:[]string{"ledger:reconcile:read","ledger:reconcile:approve"}}
	if !permitted(i,routes["ledger.reconcile.case.list"]) { t.Fatal("case reader denied") }
	if permitted(i,routes["ledger.reconcile.case.assign"]) { t.Fatal("read-only operator may manage cases") }
	if !permitted(i,routes["ledger.reconcile.case.approve"]) { t.Fatal("approver denied") }
	if permitted(i,routes["ledger.reconcile.case.add-evidence"]) { t.Fatal("operator without evidence permission may upload") }
	payload:=operatorPayload(i)
	if payload["actor_id"]!="admin_42" { t.Fatalf("unexpected actor identity: %#v",payload["actor_id"]) }
	perms:=payload["permissions"].([]string)
	foundRead,foundApprove:=false,false
	for _,p:=range perms { if p=="ledger.reconcile.case.read"{foundRead=true};if p=="ledger.reconcile.case.approve"{foundApprove=true} }
	if !foundRead||!foundApprove { t.Fatalf("trusted permissions not injected: %#v",perms) }
	root:=operatorPayload(system.Identity{ID:1,Root:true})
	if root["actor_id"]!="admin_1" { t.Fatal("root actor id not injected") }
	foundRootCaseAdmin:=false;for _,p:=range root["permissions"].([]string){if p=="ledger.reconcile.case.admin"{foundRootCaseAdmin=true}};if !foundRootCaseAdmin { t.Fatal("root case admin permission missing") }
}
