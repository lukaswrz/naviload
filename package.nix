{
  lib,
  buildGoModule,
}:
buildGoModule {
  pname = "naviload";
  version = "0.0.0";

  src = lib.cleanSource ./.;

  vendorHash = "sha256-iIbwI+PTolZduDdxyvFN9tWEu+q5qo9qHM2MPfqbfWI=";

  meta = {
    description = "Download starred albums from a Subsonic server";
    license = lib.licenses.isc;
    mainProgram = "naviload";
  };
}
