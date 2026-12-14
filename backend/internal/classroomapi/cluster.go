package classroomapi

import "net/http"

func (s *Server) clusterStatus(w http.ResponseWriter, r *http.Request, u user) {
	if u.GlobalRole != "admin" {
		fail(w, 403, "需要全局管理员权限")
		return
	}
	if s.Monitor == nil {
		fail(w, 503, "集群尚未启用采样")
		return
	}
	data, err := s.Monitor.Read(r.Context())
	if err != nil {
		fail(w, 503, "暂时无法读取集群采样")
		return
	}
	reply(w, 200, data)
}
