#!/usr/bin/env python3
import hashlib,importlib.util,pathlib,shutil,subprocess,tempfile,unittest
R=pathlib.Path(__file__).resolve().parents[1]
s=importlib.util.spec_from_file_location('prepare',R/'scripts/prepare.py');m=importlib.util.module_from_spec(s);s.loader.exec_module(m)
class Preparation(unittest.TestCase):
 def test_only_the_two_fingerprinted_firmware_variants_are_accepted(self):
  self.assertEqual(m.FIRMWARE[b'BD_FLYMODEMMU5250V1.0.0B28'],'B28')
  self.assertEqual(m.FIRMWARE[b'BD_CNMU5250V1.0.0B31'],'B31')
  self.assertNotIn(b'BD_CNMU5250V1.0.0B27',m.FIRMWARE)
 def test_stock_patch_and_auth_route(self):
  examples={'index.html':b'<ul class="main-navigation-list"><li>stock<ul><li>nested</li></ul></li></ul><script data-main="js/main">','js/main.js':b'require.config({paths:abc','js/config/ufi/U60Pro/menu.js':b'define(function(){return[{hash:"#login",path:"login"},{hash:"#home",path:"auth/home"}]});'}
  for name,data in examples.items():
   patched=m.patch_web(name,data,m.sha(data));self.assertNotEqual(patched,data)
   with self.assertRaises(ValueError):m.patch_web(name,patched,m.sha(data))
  menu=m.patch_web('js/config/ufi/U60Pro/menu.js',examples['js/config/ufi/U60Pro/menu.js'],m.sha(examples['js/config/ufi/U60Pro/menu.js']))
  self.assertIn(b'requireLogin:!0',menu)
  self.assertEqual(menu.count(b'path:"auth/u60-enhanced"'),7)
  self.assertLess(menu.index(b'#login'),menu.index(b'#home'))
  self.assertLess(menu.index(b'#home'),menu.index(b'#u60_enhanced'))
 def test_menu_added_after_nested_stock_entries(self):
  data=b'<ul class="main-navigation-list"><li>stock<ul><li>nested</li></ul></li></ul><script data-main="js/main">'
  result=m.patch_web('index.html',data,m.sha(data))
  self.assertIn(b'nested</li></ul></li><li class="navigation-drawer -u60-enhanced"><div class="label">',result)
  self.assertIn(b'#u60_enhanced_clash',result)
  broken=b'<ul class="main-navigation-list"><script data-main="js/main">'
  with self.assertRaises(ValueError):m.patch_web('index.html',broken,m.sha(broken))
 def test_menu_icon_is_injected_when_factory_head_is_present(self):
  data=b'<head></head><ul class="main-navigation-list"><li>stock</li></ul><script data-main="js/main">'
  result=m.patch_web('index.html',data,m.sha(data))
  self.assertIn(b'id="u60-enhanced-navigation-style"',result)
  self.assertIn(b'data:image/svg+xml',result)
 def test_ambiguous_marker_refused(self):
  data=b'require.config({paths:require.config({paths:'
  with self.assertRaises(ValueError):m.patch_web('js/main.js',data,m.sha(data))
 def test_home_dual_sim_patch_prevents_slot2_reload_loop(self):
  sample=b'var w=t.getSimSlotInfo();r.pageState={NO_SIM:0,WAIT_PIN:1,WAIT_PUK:2,PUK_LOCKED:3,OK:4};r.page=e.observable(r.pageState.OK);if('+m.HOME_SIM_OLD.encode('utf-8')+b'{}'
  patched=m.patch_web('js/auth/home.js',sample,m.sha(sample))
  self.assertIn(b'sim2_states',patched)
  self.assertNotIn(b'location.reload',patched)
  with self.assertRaises(ValueError):m.patch_web('js/auth/home.js',patched,m.sha(sample))
  node_bin=shutil.which('node')
  if node_bin:
   js_body=patched.decode('utf-8')
   script='''
const assert=require('assert');
function evalHome(slotInfo,pinData){
 let reloaded=false;
 const location={reload:()=>{reloaded=true;}};
 const e={observable:(v)=>{let val=v;return function(nv){if(arguments.length)val=nv;return val;};}};
 const r={};
 const t={getSimSlotInfo:()=>slotInfo,getPinData:()=>pinData};
 '''+js_body+'''
 return {page:r.page(),reloaded};
}
// Case 1: SIM slot 2 active & ready, slot 1 empty -> stays OK without reload
let res=evalHome({simcard_active_slot_temp:'2',sim_states:'',sim2_states:'sim ready'},{current_sim_slot:'2',sim_states:'',pinnumber:'3',puknumber:'10',sim2_states:'sim ready',sim2_pinnumber:'3',sim2_puknumber:'10'});
assert.strictEqual(res.reloaded,false);
assert.strictEqual(res.page,4);
// Case 2: SIM slot 2 active & wait pin -> WAIT_PIN
res=evalHome({simcard_active_slot_temp:'2',sim_states:'',sim2_states:'wait pin'},{current_sim_slot:'2',sim_states:'',pinnumber:'3',puknumber:'10',sim2_states:'wait pin',sim2_pinnumber:'3',sim2_puknumber:'10'});
assert.strictEqual(res.reloaded,false);
assert.strictEqual(res.page,1);
// Case 3: SIM slot 1 active & sim undetected -> NO_SIM
res=evalHome({simcard_active_slot_temp:'1',sim_states:'sim undetected',sim2_states:''},{current_sim_slot:'1',sim_states:'sim undetected',pinnumber:'3',puknumber:'10',sim2_states:'',sim2_pinnumber:'3',sim2_puknumber:'10'});
assert.strictEqual(res.reloaded,false);
assert.strictEqual(res.page,0);
// Case 4: Active slot states empty string -> stays OK without reload
res=evalHome({simcard_active_slot_temp:'1',sim_states:'',sim2_states:''},{current_sim_slot:'1',sim_states:'',pinnumber:'3',puknumber:'10',sim2_states:'',sim2_pinnumber:'3',sim2_puknumber:'10'});
assert.strictEqual(res.reloaded,false);
assert.strictEqual(res.page,4);
'''
   subprocess.check_call([node_bin,'-e',script])
 def test_manifest_extra_and_symlink_refused(self):
  with tempfile.TemporaryDirectory() as td:
   root=pathlib.Path(td);(root/'safe').write_text('demo');m.manifest(root);m.verify(root)
   (root/'private').write_text('synthetic')
   with self.assertRaises(ValueError):m.verify(root)
   (root/'private').unlink();(root/'link').symlink_to(root/'safe')
   with self.assertRaises(ValueError):m.verify(root)
if __name__=='__main__':unittest.main()
