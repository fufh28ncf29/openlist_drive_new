local mp = require "mp"
local file = os.getenv("DRIVE_PLAYBACK_STATE")
local last, length = -1, 0
local function save(code)
  local p = mp.get_property_number("time-pos")
  local d = mp.get_property_number("duration")
  if p and d and d > 0 then
    last, length = math.floor(p*1000), math.floor(d*1000)
  end
  local f = io.open(file, "a")
  if f then
    f:write(last, " ", length, " ", code, "\n")
    f:close()
  end
end
mp.add_periodic_timer(1, function() save(0) end)
mp.register_event("end-file", function(e)
  if e.reason == "eof" then save(2)
  elseif e.reason == "error" then save(3)
  else save(1) end
end)
