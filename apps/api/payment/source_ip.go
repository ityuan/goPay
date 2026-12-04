package payment
import("net";"net/http";"net/netip")
// The current deployment binds to loopback. Only the actual TCP peer is
// trusted; forwarding headers are deliberately ignored. For a reverse proxy
// this means the proxy address, not the original client. Do not configure an
// allowlist with a shared proxy address to represent end-user IP restrictions.
func directPeer(r *http.Request)string{
 host,_,e:=net.SplitHostPort(r.RemoteAddr);if e!=nil{return ""};a,e:=netip.ParseAddr(host);if e!=nil||a.Zone()!=""{return ""};return a.Unmap().String()
}
